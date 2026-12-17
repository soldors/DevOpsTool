package ssh

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"
)

func TestZmodemReceiveProgress(t *testing.T) {
	content := zmodemTestPayload(2500)
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	peerErr := make(chan error, 1)
	go func() { peerErr <- zmodemTestDownloadPeer(server, false, "download.bin", content, false) }()

	var mu sync.Mutex
	var progress []ZmodemProgress
	files, err := ReceiveZmodem(ctx, client, ZmodemReceiveOptions{
		Dir:          t.TempDir(),
		Timeout:      2 * time.Second,
		DisableCRC32: true,
		Progress: func(p ZmodemProgress) {
			mu.Lock()
			progress = append(progress, p)
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("ReceiveZmodem: %v", err)
	}
	if perr := <-peerErr; perr != nil {
		t.Fatalf("peer: %v", perr)
	}
	if len(files) != 1 {
		t.Fatalf("received %d files, want 1", len(files))
	}
	mu.Lock()
	defer mu.Unlock()
	if len(progress) < 2 {
		t.Fatalf("progress callbacks = %d, want >= 2", len(progress))
	}
	last := progress[len(progress)-1]
	if last.Direction != ZmodemDownload || last.FileName != "download.bin" ||
		last.Total != int64(len(content)) || last.Bytes != int64(len(content)) {
		t.Fatalf("final progress = %+v, want download.bin total/bytes %d", last, len(content))
	}
	for i, p := range progress {
		if p.Direction != ZmodemDownload || p.FileName != "download.bin" || p.Total != int64(len(content)) {
			t.Fatalf("progress[%d] = %+v", i, p)
		}
		if p.Bytes < 0 || p.Bytes > int64(len(content)) {
			t.Fatalf("progress[%d] bytes out of range: %+v", i, p)
		}
		if i > 0 && p.Bytes < progress[i-1].Bytes {
			t.Fatalf("progress bytes went backwards: %+v -> %+v", progress[i-1], p)
		}
	}
}

func TestZmodemSendProgress(t *testing.T) {
	content := zmodemTestPayload(2500)
	content2 := zmodemTestPayload(1300)
	wantFiles := []zmodemTestPeerFile{
		{name: "up.bin", data: content},
		{name: "second.bin", data: content2},
	}
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	peerErr := make(chan error, 1)
	go func() { peerErr <- zmodemTestUploadPeer(server, false, wantFiles) }()

	var mu sync.Mutex
	var progress []ZmodemProgress
	err := SendZmodem(ctx, client, []ZmodemFile{
		{Name: "up.bin", Data: content},
		{Name: "second.bin", Data: content2},
	}, ZmodemSendOptions{
		Timeout: 2 * time.Second,
		Progress: func(p ZmodemProgress) {
			mu.Lock()
			progress = append(progress, p)
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("SendZmodem: %v", err)
	}
	if perr := <-peerErr; perr != nil {
		t.Fatalf("peer: %v", perr)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(progress) < 4 {
		t.Fatalf("progress callbacks = %d, want >= 4", len(progress))
	}
	lastByName := map[string]ZmodemProgress{}
	for _, p := range progress {
		if p.Direction != ZmodemUpload || p.FileName == "" || p.Total <= 0 ||
			p.Bytes < 0 || p.Bytes > p.Total {
			t.Fatalf("invalid progress: %+v", p)
		}
		lastByName[p.FileName] = p
	}
	for _, want := range wantFiles {
		got, ok := lastByName[want.name]
		if !ok {
			t.Fatalf("missing progress for %q", want.name)
		}
		if got.Total != int64(len(want.data)) || got.Bytes != int64(len(want.data)) {
			t.Fatalf("final progress %q = %+v, want %d", want.name, got, len(want.data))
		}
	}
}
