package s3client

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"golang.org/x/sync/errgroup"
)

const (
	// defaultPartSize is both the multipart part size and the largest
	// object sent as a single PUT.
	defaultPartSize = 64 << 20
	// maxParts is S3's limit on parts per upload; bigger objects get
	// bigger parts.
	maxParts = 10_000
	// partConcurrency bounds parallel part uploads per object.
	partConcurrency = 8
)

type completedPart struct {
	PartNumber int
	ETag       string
}

// PutFile uploads an object of any size. S3 caps a single PUT at 5 GB,
// which large weight shards exceed, so content bigger than one part goes
// up as a multipart upload. payloadSHA256 is the hex sha256 of the whole
// content, used when it fits in one PUT; parts are hashed here.
func (c *Client) PutFile(ctx context.Context, key string, content io.ReaderAt, size int64, payloadSHA256 string) error {
	if size <= c.partSize {
		return c.Put(ctx, key, io.NewSectionReader(content, 0, size), size, payloadSHA256)
	}
	uploadID, err := c.createMultipart(ctx, key)
	if err != nil {
		return err
	}
	if err := c.uploadParts(ctx, key, uploadID, content, size); err != nil {
		// Abandoned parts are billed until aborted, so clean up even when
		// ctx was canceled.
		return errors.Join(err, c.abortMultipart(context.WithoutCancel(ctx), key, uploadID))
	}
	return nil
}

func (c *Client) uploadParts(ctx context.Context, key, uploadID string, content io.ReaderAt, size int64) error {
	partSize := max(c.partSize, (size+maxParts-1)/maxParts)
	parts := make([]completedPart, (size+partSize-1)/partSize)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(partConcurrency)
	for i := range parts {
		g.Go(func() error {
			offset := int64(i) * partSize
			part := io.NewSectionReader(content, offset, min(partSize, size-offset))
			etag, err := c.uploadPart(gctx, key, uploadID, i+1, part)
			parts[i] = completedPart{PartNumber: i + 1, ETag: etag}
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return err
	}
	return c.completeMultipart(ctx, key, uploadID, parts)
}

func (c *Client) createMultipart(ctx context.Context, key string) (string, error) {
	var created struct {
		UploadID string `xml:"UploadId"`
	}
	if err := c.postXML(ctx, key, url.Values{"uploads": {""}}, nil, &created); err != nil {
		return "", err
	}
	if created.UploadID == "" {
		return "", fmt.Errorf("s3client: POST %s: no upload id in response", key)
	}
	return created.UploadID, nil
}

func (c *Client) uploadPart(ctx context.Context, key, uploadID string, number int, part *io.SectionReader) (string, error) {
	h := sha256.New()
	if _, err := io.Copy(h, part); err != nil {
		return "", fmt.Errorf("s3client: hashing part %d of %s: %w", number, key, err)
	}
	if _, err := part.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	query := url.Values{"partNumber": {strconv.Itoa(number)}, "uploadId": {uploadID}}
	req, err := c.newRequest(ctx, http.MethodPut, key, query, part)
	if err != nil {
		return "", err
	}
	req.ContentLength = part.Size()
	resp, err := c.do(req, hex.EncodeToString(h.Sum(nil)))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", drainError(resp, "PUT", key)
	}
	resp.Body.Close()
	return resp.Header.Get("ETag"), nil
}

func (c *Client) completeMultipart(ctx context.Context, key, uploadID string, parts []completedPart) error {
	body, err := xml.Marshal(struct {
		XMLName xml.Name        `xml:"CompleteMultipartUpload"`
		Parts   []completedPart `xml:"Part"`
	}{Parts: parts})
	if err != nil {
		return err
	}
	// S3 can fail a completion after it has already answered 200: success
	// is the result document, not the status.
	var result struct {
		XMLName xml.Name
		xmlError
	}
	if err := c.postXML(ctx, key, url.Values{"uploadId": {uploadID}}, body, &result); err != nil {
		return err
	}
	if result.XMLName.Local != "CompleteMultipartUploadResult" {
		return fmt.Errorf("s3client: completing upload of %s: %s: %s", key, result.Code, result.Message)
	}
	return nil
}

func (c *Client) abortMultipart(ctx context.Context, key, uploadID string) error {
	req, err := c.newRequest(ctx, http.MethodDelete, key, url.Values{"uploadId": {uploadID}}, nil)
	if err != nil {
		return err
	}
	resp, err := c.do(req, EmptyPayloadSHA256)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusNoContent {
		return drainError(resp, "DELETE", key)
	}
	resp.Body.Close()
	return nil
}

// postXML sends a POST and decodes the XML answer into out.
func (c *Client) postXML(ctx context.Context, key string, query url.Values, body []byte, out any) error {
	req, err := c.newRequest(ctx, http.MethodPost, key, query, bytes.NewReader(body))
	if err != nil {
		return err
	}
	sum := sha256.Sum256(body)
	resp, err := c.do(req, hex.EncodeToString(sum[:]))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return readError(resp, "POST", key)
	}
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out); err != nil {
		return fmt.Errorf("s3client: POST %s: decoding response: %w", key, err)
	}
	return nil
}
