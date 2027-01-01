package s3client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// unsignedPayload is the payload hash of presigned requests, whose body is
// unknown when they are signed.
const unsignedPayload = "UNSIGNED-PAYLOAD"

// PresignGet returns a URL that lets anyone holding it GET the object until
// it expires. S3 allows at most 7 days, and a URL signed with temporary
// credentials dies with them. Anonymous clients get the plain URL.
func (c *Client) PresignGet(ctx context.Context, key string, expires time.Duration) (string, error) {
	req, err := c.newRequest(ctx, http.MethodGet, key, nil, nil)
	if err != nil {
		return "", err
	}
	creds, err := c.creds.Credentials(ctx)
	if err != nil {
		return "", fmt.Errorf("s3client: resolving credentials: %w", err)
	}
	if creds.IsZero() {
		return req.URL.String(), nil
	}
	t := c.now().UTC()
	query := url.Values{
		"X-Amz-Algorithm":     {signAlgorithm},
		"X-Amz-Credential":    {creds.AccessKeyID + "/" + credentialScope(t, c.region)},
		"X-Amz-Date":          {t.Format(timeFormat)},
		"X-Amz-Expires":       {strconv.Itoa(int(expires.Seconds()))},
		"X-Amz-SignedHeaders": {"host"},
	}
	if creds.SessionToken != "" {
		query.Set("X-Amz-Security-Token", creds.SessionToken)
	}
	canonicalRequest := strings.Join([]string{
		req.Method,
		uriEncode(req.URL.Path, false),
		canonicalQuery(query),
		"host:" + req.URL.Host + "\n",
		"host",
		unsignedPayload,
	}, "\n")
	query.Set("X-Amz-Signature", signature(creds, c.region, canonicalRequest, t))
	req.URL.RawQuery = canonicalQuery(query)
	return req.URL.String(), nil
}
