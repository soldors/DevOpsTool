package ssh

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	gossh "golang.org/x/crypto/ssh"
)

func TestSSHIntegrationZmodemPreservesLateDestination(t *testing.T) {
	c, s := net.Pipe()
	defer s.Close()
	dir := t.TempDir()
	path := filepath.Join(dir, "download.bin")
	created := false
	peerDone := make(chan struct{})
	go func() {
		defer close(peerDone)
		_ = zmodemTestDownloadPeer(s, false, "download.bin", zmodemTestPayload(2500), false)
	}()
	defer func() { c.Close(); <-peerDone }()
	_, err := ReceiveZmodem(context.Background(), c, ZmodemReceiveOptions{Dir: dir, Timeout: time.Second * 2, DisableCRC32: true, Progress: func(p ZmodemProgress) {
		if !created && p.Bytes > 0 {
			if e := os.WriteFile(path, []byte("other"), 0600); e != nil {
				t.Error(e)
			}
			created = true
		}
	}})
	b, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if err == nil || !created || string(b) != "other" {
		t.Fatalf("created=%v final size=%d err=%v", created, len(b), err)
	}
}

// Model an SSH server that never answers the channel open request.
type integrationBlockedConn struct {
	gossh.Conn
	ready, release, exited chan struct{}
}

func (c *integrationBlockedConn) OpenChannel(string, []byte) (gossh.Channel, <-chan *gossh.Request, error) {
	defer close(c.exited)
	close(c.ready)
	<-c.release
	return nil, nil, context.Canceled
}

func TestSSHIntegrationMonitorStopDuringChannelOpen(t *testing.T) {
	c := &integrationBlockedConn{ready: make(chan struct{}), release: make(chan struct{}), exited: make(chan struct{})}
	m := NewRemoteMonitor(&gossh.Client{Conn: c}, time.Second)
	m.sampleTimeout = 30 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.Start(ctx, func(RemoteMetrics) {})
	select {
	case <-c.ready:
	case <-time.After(time.Second):
		close(c.release)
		cancel()
		m.Stop()
		t.Fatal("probe not started")
	}
	done := make(chan struct{})
	go func() { m.Stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(300 * time.Millisecond):
		t.Error("Stop blocked 300ms despite 30ms timeout")
	}
	close(c.release)
	select {
	case <-c.exited:
	case <-time.After(time.Second):
		t.Fatal("channel probe did not exit after release")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Stop did not exit after release")
	}
}

func TestSSHIntegrationUploadReadsBlocks(t *testing.T) {
	p := filepath.Join(t.TempDir(), "payload")
	if err := os.WriteFile(p, []byte("abcdef"), 0600); err != nil {
		t.Fatal(err)
	}
	rf, err := zmodemResolveFile(ZmodemFile{Path: p})
	if err != nil {
		t.Fatal(err)
	}
	if rf.file == nil {
		t.Fatal("expected file-backed reader")
	}
	defer rf.file.Close()
	b := make([]byte, 3)
	for _, v := range []struct {
		at   int64
		want string
	}{{3, "def"}, {0, "abc"}} {
		if _, err := rf.source.ReadAt(b, v.at); err != nil || string(b) != v.want {
			t.Fatalf("offset %d: %v %q", v.at, err, b)
		}
	}
}
func TestSSHIntegrationIndependentWriters(t *testing.T) {
	makeWriter := func() (*Session, net.Conn) {
		w, r := net.Pipe()
		s := &Session{stdin: w, pumpDone: make(chan struct{})}
		t.Cleanup(func() { close(s.pumpDone); r.Close(); w.Close() })
		return s, r
	}
	slow, _ := makeWriter()
	fast, r := makeWriter()
	if err := slow.QueueInput([]byte("blocked"), nil); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"a", "b"} {
		if err := fast.QueueInput([]byte(v), nil); err != nil {
			t.Fatal(err)
		}
	}
	r.SetReadDeadline(time.Now().Add(time.Second))
	buf := make([]byte, 1)
	for _, want := range []byte("ab") {
		if _, err := r.Read(buf); err != nil || buf[0] != want {
			t.Fatalf("write order: %q %v", buf, err)
		}
	}
}
