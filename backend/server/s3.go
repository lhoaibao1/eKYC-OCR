package server

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

// Object storage (owner, 2026-10-22: RustFS on this VPS, S3-compatible, path-style). A small S3 client — PUT, GET,
// DELETE, LIST — signed with AWS Signature V4, so HUB needs no SDK. Settings come from S3_* in the environment or
// secrets/s3.env (owner-provided, root-only): S3_ENDPOINT, S3_REGION, S3_ACCESS_KEY, S3_SECRET_KEY.
type s3Client struct {
	endpoint, region, access, secret string
	http                             *http.Client
}

// loadS3 reads the storage settings; nil when none are set.
func loadS3() *s3Client {
	vals := map[string]string{}
	if f, err := os.Open("secrets/s3.env"); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			if k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "="); ok && !strings.HasPrefix(k, "#") {
				vals[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
		}
		f.Close()
	}
	get := func(k string) string {
		if v := os.Getenv(k); v != "" {
			return v
		}
		return vals[k]
	}
	c := &s3Client{endpoint: strings.TrimRight(get("S3_ENDPOINT"), "/"), region: get("S3_REGION"), access: get("S3_ACCESS_KEY"), secret: get("S3_SECRET_KEY"), http: &http.Client{Timeout: 10 * time.Minute}}
	if c.endpoint == "" || c.access == "" || c.secret == "" {
		return nil
	}
	if c.region == "" {
		c.region = "us-east-1"
	}
	return c
}

func s3Escape(key string) string {
	parts := strings.Split(key, "/")
	for i, p := range parts {
		parts[i] = strings.ReplaceAll(url.PathEscape(p), "+", "%2B")
	}
	return strings.Join(parts, "/")
}

// do sends one signed request (path-style: /bucket/key).
func (c *s3Client) do(ctx context.Context, method, bucket, key string, query url.Values, body []byte, contentType string) (*http.Response, error) {
	path := "/" + bucket
	if key != "" {
		path += "/" + s3Escape(key)
	}
	u, err := url.Parse(c.endpoint + path)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(query))
	for k := range query {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	qs := make([]string, 0, len(keys))
	for _, k := range keys {
		qs = append(qs, url.QueryEscape(k)+"="+strings.ReplaceAll(url.QueryEscape(query.Get(k)), "+", "%20"))
	}
	u.RawQuery = strings.Join(qs, "&")
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	amzDate, day := now.Format("20060102T150405Z"), now.Format("20060102")
	sum := sha256.Sum256(body)
	payload := hex.EncodeToString(sum[:])
	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("x-amz-content-sha256", payload)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	signed := "host;x-amz-content-sha256;x-amz-date"
	canonical := strings.Join([]string{method, u.EscapedPath(), u.RawQuery,
		"host:" + u.Host + "\nx-amz-content-sha256:" + payload + "\nx-amz-date:" + amzDate + "\n", signed, payload}, "\n")
	scope := day + "/" + c.region + "/s3/aws4_request"
	h := sha256.Sum256([]byte(canonical))
	toSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + hex.EncodeToString(h[:])
	mac := func(k []byte, s string) []byte { m := hmac.New(sha256.New, k); m.Write([]byte(s)); return m.Sum(nil) }
	k := mac(mac(mac(mac([]byte("AWS4"+c.secret), day), c.region), "s3"), "aws4_request")
	req.Header.Set("Authorization", fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s", c.access, scope, signed, hex.EncodeToString(mac(k, toSign))))
	return c.http.Do(req)
}

func s3Fail(resp *http.Response) error {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 400))
	return fmt.Errorf("s3 %s: %s", resp.Status, strings.TrimSpace(string(b)))
}

func (c *s3Client) Put(ctx context.Context, bucket, key string, body []byte, contentType string) error {
	resp, err := c.do(ctx, http.MethodPut, bucket, key, nil, body, contentType)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return s3Fail(resp)
	}
	return nil
}

func (c *s3Client) Get(ctx context.Context, bucket, key string) ([]byte, error) {
	resp, err := c.do(ctx, http.MethodGet, bucket, key, nil, nil, "")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, s3Fail(resp)
	}
	return io.ReadAll(resp.Body)
}

func (c *s3Client) Delete(ctx context.Context, bucket, key string) error {
	resp, err := c.do(ctx, http.MethodDelete, bucket, key, nil, nil, "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 && resp.StatusCode != http.StatusNotFound {
		return s3Fail(resp)
	}
	return nil
}

// List returns every key under prefix (ListObjectsV2, all pages).
func (c *s3Client) List(ctx context.Context, bucket, prefix string) ([]string, error) {
	objs, err := c.ListObjects(ctx, bucket, prefix)
	keys := make([]string, len(objs))
	for i, o := range objs {
		keys[i] = o.Key
	}
	return keys, err
}

type s3Object struct {
	Key      string    `xml:"Key"`
	Size     int64     `xml:"Size"`
	Modified time.Time `xml:"LastModified"`
}

// ListObjects returns every object (key and size) under prefix.
func (c *s3Client) ListObjects(ctx context.Context, bucket, prefix string) ([]s3Object, error) {
	var out []s3Object
	token := ""
	for {
		q := url.Values{"list-type": {"2"}, "prefix": {prefix}}
		if token != "" {
			q.Set("continuation-token", token)
		}
		resp, err := c.do(ctx, http.MethodGet, bucket, "", q, nil, "")
		if err != nil {
			return nil, err
		}
		if resp.StatusCode/100 != 2 {
			err := s3Fail(resp)
			resp.Body.Close()
			return nil, err
		}
		var page struct {
			Contents  []s3Object `xml:"Contents"`
			Truncated bool       `xml:"IsTruncated"`
			Next      string     `xml:"NextContinuationToken"`
		}
		err = xml.NewDecoder(resp.Body).Decode(&page)
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		out = append(out, page.Contents...)
		if !page.Truncated || page.Next == "" {
			return out, nil
		}
		token = page.Next
	}
}
