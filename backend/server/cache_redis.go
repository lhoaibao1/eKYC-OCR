package server

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Redis (owner, 2026-10-24: "thêm redis … để phân bổ"): HUB's own instance, docker 3rdvn-hub-redis on
// 127.0.0.1:16379, password in secrets/cache.env (REDIS_ADDR, REDIS_PASSWORD; the system Redis on :6379 is not
// ours). It holds short-lived things only — nothing here is the record of money or orders:
//   - the dashboard numbers each phone asks for on every open (cachedGET), keyed by person, unit, query and the
//     unit's live data fingerprints, so a new order or status change is a new key at once;
//   - the Zalo Mini App's Google / Microsoft hand-off codes (oauth_mini.go), which then survive an API restart.
// When Redis is down everything works as before, uncached. A tiny RESP client: GET, SET EX, DEL — no SDK.

type redisClient struct {
	addr, password string
	mu             sync.Mutex
	conn           net.Conn
	rd             *bufio.Reader
	downUntil      time.Time
}

var hubRedis = loadRedis()

func loadRedis() *redisClient {
	vals := map[string]string{}
	if raw, err := os.ReadFile("secrets/cache.env"); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok && !strings.HasPrefix(k, "#") {
				vals[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
		}
	}
	get := func(k string) string {
		if v := os.Getenv(k); v != "" {
			return v
		}
		return vals[k]
	}
	if get("REDIS_ADDR") == "" {
		return nil
	}
	return &redisClient{addr: get("REDIS_ADDR"), password: get("REDIS_PASSWORD")}
}

// do sends one command and reads one reply; on any error the connection is dropped and Redis is skipped for 10 s.
func (c *redisClient) do(args ...string) (any, error) {
	if c == nil {
		return nil, errors.New("redis off")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Now().Before(c.downUntil) {
		return nil, errors.New("redis down")
	}
	fail := func(err error) (any, error) {
		if c.conn != nil {
			c.conn.Close()
		}
		c.conn, c.rd = nil, nil
		c.downUntil = time.Now().Add(10 * time.Second)
		return nil, err
	}
	if c.conn == nil {
		conn, err := net.DialTimeout("tcp", c.addr, 300*time.Millisecond)
		if err != nil {
			return fail(err)
		}
		c.conn, c.rd = conn, bufio.NewReader(conn)
		if c.password != "" {
			if err := c.write("AUTH", c.password); err != nil {
				return fail(err)
			}
			if _, err := c.read(); err != nil {
				return fail(err)
			}
		}
	}
	if err := c.write(args...); err != nil {
		return fail(err)
	}
	v, err := c.read()
	if err != nil {
		var re redisError
		if errors.As(err, &re) {
			return nil, err // a reply error; the connection is fine
		}
		return fail(err)
	}
	return v, nil
}

type redisError string

func (e redisError) Error() string { return string(e) }

func (c *redisClient) write(args ...string) error {
	var b bytes.Buffer
	fmt.Fprintf(&b, "*%d\r\n", len(args))
	for _, a := range args {
		fmt.Fprintf(&b, "$%d\r\n%s\r\n", len(a), a)
	}
	_ = c.conn.SetDeadline(time.Now().Add(500 * time.Millisecond))
	_, err := c.conn.Write(b.Bytes())
	return err
}

func (c *redisClient) read() (any, error) {
	line, err := c.rd.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimRight(line, "\r\n")
	if line == "" {
		return nil, errors.New("redis: empty reply")
	}
	switch line[0] {
	case '+':
		return line[1:], nil
	case '-':
		return nil, redisError(line[1:])
	case ':':
		return strconv.ParseInt(line[1:], 10, 64)
	case '$':
		n, err := strconv.Atoi(line[1:])
		if err != nil {
			return nil, err
		}
		if n < 0 {
			return nil, nil
		}
		buf := make([]byte, n+2)
		if _, err := ioReadFull(c.rd, buf); err != nil {
			return nil, err
		}
		return buf[:n], nil
	}
	return nil, fmt.Errorf("redis: unexpected reply %q", line)
}

func ioReadFull(r *bufio.Reader, buf []byte) (int, error) {
	n := 0
	for n < len(buf) {
		m, err := r.Read(buf[n:])
		n += m
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

func (c *redisClient) Get(key string) ([]byte, bool) {
	v, err := c.do("GET", key)
	if b, ok := v.([]byte); ok && err == nil {
		return b, true
	}
	return nil, false
}

func (c *redisClient) Set(key string, val []byte, ttl time.Duration) {
	_, _ = c.do("SET", key, string(val), "EX", strconv.Itoa(int(ttl.Seconds())))
}

// Take reads a key and deletes it (GETDEL).
func (c *redisClient) Take(key string) ([]byte, bool) {
	v, err := c.do("GETDEL", key)
	if b, ok := v.([]byte); ok && err == nil {
		return b, true
	}
	return nil, false
}

// liveStamp: the unit's last data fingerprints (live.go) in one short string; empty when no page is watching.
func (h *liveHub) stamp(tenant uuid.UUID) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	fp := h.last[tenant]
	if len(fp) == 0 {
		return ""
	}
	keys := make([]string, 0, len(fp))
	for k := range fp {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k + "=" + fp[k] + ";")
	}
	return b.String()
}

// cachedGET answers a read from Redis when the same person asked the same thing of an unchanged unit within ttl;
// otherwise it runs the handler and keeps a 200 answer. A unit nobody watches live is cached for 15 s at most.
func (s *Server) cachedGET(ttl time.Duration, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenant, ok1 := platformhttp.TenantID(r.Context())
		user, ok2 := platformhttp.UserID(r.Context())
		if hubRedis == nil || !ok1 || !ok2 || r.Method != http.MethodGet {
			next(w, r)
			return
		}
		stamp := s.live.stamp(tenant)
		if stamp == "" && ttl > 15*time.Second {
			ttl = 15 * time.Second
		}
		sum := sha256.Sum256([]byte(r.URL.Path + "?" + r.URL.RawQuery + "|" + r.Header.Get("X-Tenant-ID") + "|" + stamp))
		key := "hub:get:" + tenant.String() + ":" + user.String() + ":" + hex.EncodeToString(sum[:12])
		if body, ok := hubRedis.Get(key); ok {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Hub-Cache", "hit")
			_, _ = w.Write(body)
			return
		}
		rec := &recordWriter{ResponseWriter: w, status: http.StatusOK}
		next(rec, r)
		if rec.status == http.StatusOK && rec.buf.Len() > 0 && rec.buf.Len() < 2<<20 {
			hubRedis.Set(key, rec.buf.Bytes(), ttl)
		}
	}
}

type recordWriter struct {
	http.ResponseWriter
	status int
	buf    bytes.Buffer
}

func (w *recordWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *recordWriter) Write(b []byte) (int, error) {
	w.buf.Write(b)
	return w.ResponseWriter.Write(b)
}
