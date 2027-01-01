package dy

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// pipeListener hands a server the far ends of in-memory connections, so that
// the test runs on synctest's clock.
type pipeListener struct {
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}
func (l *pipeListener) Close() error   { l.once.Do(func() { close(l.done) }); return nil }
func (l *pipeListener) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 443} }

// mutedConn goes quiet once muted: writes still succeed and nothing comes
// back, as through a local proxy whose own upstream died.
type mutedConn struct {
	net.Conn
	muted  chan struct{}
	closed chan struct{}
	once   sync.Once
}

func (c *mutedConn) isMuted() bool {
	select {
	case <-c.muted:
		return true
	default:
		return false
	}
}

func (c *mutedConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if c.isMuted() {
		<-c.closed
		return 0, net.ErrClosed
	}
	return n, err
}

func (c *mutedConn) Write(p []byte) (int, error) {
	if c.isMuted() {
		return len(p), nil
	}
	return c.Conn.Write(p)
}

func (c *mutedConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return c.Conn.Close()
}

// The feed and the comments share one HTTP/2 connection. When it goes quiet
// without closing, both are read over a new one within seconds (#1882).
func TestReadsLeaveAQuietConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ln := &pipeListener{conns: make(chan net.Conn), done: make(chan struct{})}
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.ProtoMajor != 2 {
				t.Errorf("%s came over %s", r.URL.Path, r.Proto)
			}
			if strings.HasSuffix(r.URL.Path, "/comment/list/") {
				io.WriteString(w, `{"status_code":0,"comments":[{"cid":"1","text":"hi"}]}`)
				return
			}
			io.WriteString(w, `{"status_code":0,"aweme_list":[]}`)
		}))
		srv.Listener.Close()
		srv.Listener, srv.EnableHTTP2 = ln, true
		srv.StartTLS()
		defer srv.Close()

		var dialed []*mutedConn
		tr := &http.Transport{ForceAttemptHTTP2: true, TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
		tr.DialContext = func(context.Context, string, string) (net.Conn, error) {
			near, far := net.Pipe()
			c := &mutedConn{Conn: near, muted: make(chan struct{}), closed: make(chan struct{})}
			dialed = append(dialed, c)
			ln.conns <- far
			return c, nil
		}
		defer tr.CloseIdleConnections()
		c, err := NewAt(t.TempDir(), tr)
		if err != nil {
			t.Fatal(err)
		}
		c.login.Store(&login{cookie: "ttwid=x"})
		c.needAnon.Store(false)

		if _, err := c.Feed(); err != nil {
			t.Fatal(err)
		}
		close(dialed[0].muted)

		start := time.Now()
		cs, err := c.Comments("1")()
		if took := time.Since(start); err != nil || len(cs) != 1 || took > 12*time.Second {
			t.Errorf("comments after the connection went quiet: %d in %v, %v", len(cs), took, err)
		}
		start = time.Now()
		if _, err := c.Feed(); err != nil || time.Since(start) > time.Second {
			t.Errorf("the feed after it: %v, %v", time.Since(start), err)
		}
		if len(dialed) != 2 {
			t.Errorf("%d connections, want 2", len(dialed))
		}
	})
}

// A write is never sent again after the connection is lost: it may have
// arrived (#419).
func TestWritesAreNotSentAgainOnALostConnection(t *testing.T) {
	sent := map[string]int{}
	c, err := NewAt(t.TempDir(), lostConn(func(r *http.Request) { sent[r.Method]++ }))
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		if _, err := c.callWithLoginContext(t.Context(), login{cookie: "ttwid=x"}, method, "/aweme/v1/web/commit/item/digg/", "", ""); !connectionLost(err) {
			t.Fatalf("%s: %v", method, err)
		}
	}
	if sent[http.MethodGet] != 2 || sent[http.MethodPost] != 1 {
		t.Fatalf("sent %v, want a read twice and a write once", sent)
	}
}

type lostConn func(*http.Request)

func (f lostConn) RoundTrip(r *http.Request) (*http.Response, error) {
	f(r)
	return nil, errors.New("http2: client connection lost")
}
