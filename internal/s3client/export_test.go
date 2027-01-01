package s3client

// SetPartSize lets tests exercise multipart uploads with tiny objects.
func (c *Client) SetPartSize(n int64) { c.partSize = n }
