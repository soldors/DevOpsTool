package ssh

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

type TreeProgress struct {
	Done, Skipped, Failed, Total int
	Fraction                     float64
}
type treeEntry struct {
	local, remote string
	dir           bool
}

const maxTreeEntries = 5000

func SafeTreeName(name string) bool {
	return filepath.IsLocal(name) && name != "." && !strings.ContainsAny(name, "/\\:\x00") && strings.TrimRight(name, ". ") == name
}

// Plan before writing. Each directory precedes its children, including empty ones.
func walkTree(ctx context.Context, sc *SFTPClient, local, remote string, depth int, queue *[]treeEntry, p *TreeProgress) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if depth > 32 || len(*queue)+p.Skipped >= maxTreeEntries {
		return errors.New("目录超出 32 层或 5000 项限制")
	}
	var info os.FileInfo
	var err error
	if sc == nil {
		info, err = os.Lstat(local)
	} else {
		info, err = sc.client.Lstat(remote)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		p.Skipped++
		return nil
	}
	*queue = append(*queue, treeEntry{local, remote, info.IsDir()})
	if !info.IsDir() {
		return nil
	}
	visit := func(name string) error {
		if !SafeTreeName(name) {
			return fmt.Errorf("不安全的文件名 %q", name)
		}
		return walkTree(ctx, sc, filepath.Join(local, name), path.Join(remote, name), depth+1, queue, p)
	}
	if sc == nil {
		entries, e := os.ReadDir(local)
		if e != nil {
			return e
		}
		for _, entry := range entries {
			if e = visit(entry.Name()); e != nil {
				return e
			}
		}
	} else {
		entries, e := sc.client.ReadDir(remote)
		if e != nil {
			return e
		}
		for _, entry := range entries {
			if e = visit(entry.Name()); e != nil {
				return e
			}
		}
	}
	return nil
}

func PlanLocalTree(ctx context.Context, source, remoteDir string) (int, int, error) {
	var queue []treeEntry
	var p TreeProgress
	err := walkTree(ctx, nil, source, path.Join(remoteDir, filepath.Base(source)), 0, &queue, &p)
	return len(queue), p.Skipped, err
}

// TransferTree uses one authenticated channel and one serial queue per gesture.
func (sc *SFTPClient) TransferTree(ctx context.Context, dir, dest string, names []string, upload bool, report func(TreeProgress)) (p TreeProgress, err error) {
	var queue []treeEntry
	defer func() {
		if err != nil && ctx.Err() == nil {
			p.Failed++
		}
	}()
	for _, name := range names {
		local := name
		var source *SFTPClient
		if upload {
			name = filepath.Base(local)
		} else {
			source = sc
		}
		if !SafeTreeName(name) {
			return p, fmt.Errorf("非法路径 %q", name)
		}
		if err = walkTree(ctx, source, local, path.Join(dir, name), 0, &queue, &p); err != nil {
			return p, err
		}
	}
	p.Total = len(queue) + p.Skipped
	var root *os.Root
	if !upload {
		root, err = os.OpenRoot(dest)
		if err != nil {
			return p, err
		}
		defer root.Close()
	}
	for _, item := range queue {
		if err = ctx.Err(); err != nil {
			return p, err
		}
		tick := func(n, total int64) {
			fraction := 0.0
			if total > 0 {
				fraction = min(1, float64(n)/float64(total))
			}
			p.Fraction = (float64(p.Done+p.Skipped) + fraction) / float64(p.Total)
			if report != nil {
				report(p)
			}
		}
		tick(0, 0)
		if upload {
			if item.dir {
				st, e := sc.client.Lstat(item.remote)
				switch {
				case sftpNotExist(e):
					err = sc.Mkdir(ctx, item.remote)
				case e != nil:
					err = e
				case !st.IsDir():
					err = fmt.Errorf("目标不是目录 %s", item.remote)
				}
			} else {
				st, e := os.Lstat(item.local)
				if e != nil {
					return p, e
				}
				if !st.Mode().IsRegular() {
					return p, errors.New("上传源已变化")
				}
				_, err = sc.Upload(ctx, item.local, item.remote, UploadOpts{}, func(u UploadProgress) { tick(u.Bytes, u.Total) })
				sc.auditOp("upload", item.remote, err)
				if IsUploadTargetExists(err) {
					p.Skipped++
					err = nil
					continue
				}
			}
		} else if item.dir {
			st, e := root.Lstat(item.local)
			switch {
			case errors.Is(e, os.ErrNotExist):
				err = root.Mkdir(item.local, 0700)
			case e != nil:
				err = e
			case !st.IsDir():
				err = fmt.Errorf("目标不是目录 %s", item.local)
			}
		} else {
			err = sc.downloadTreeFile(ctx, root, item, tick)
			sc.auditOp("download", item.remote, err)
			if errors.Is(err, os.ErrExist) {
				p.Skipped++
				err = nil
				continue
			}
		}
		if err != nil {
			return p, err
		}
		p.Done++
	}
	p.Fraction = 1
	return p, nil
}

func (sc *SFTPClient) downloadTreeFile(ctx context.Context, root *os.Root, item treeEntry, tick func(int64, int64)) error {
	if _, e := root.Lstat(item.local); e == nil {
		return os.ErrExist
	} else if !errors.Is(e, os.ErrNotExist) {
		return e
	}
	st, e := sc.client.Lstat(item.remote)
	if e != nil {
		return e
	}
	if !st.Mode().IsRegular() {
		return errors.New("远端文件已变化")
	}
	src, e := sc.client.Open(item.remote)
	if e != nil {
		return e
	}
	defer src.Close()
	tmp := filepath.Join(filepath.Dir(item.local), ".opstool-"+rand.Text()+".part")
	file, e := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	defer root.Remove(tmp)
	n, copyErr := copyWithProgress(ctx, file, src, st.Size(), func(n int64) { tick(n, st.Size()) })
	e = file.Close()
	if copyErr != nil {
		return copyErr
	}
	if e != nil {
		return e
	}
	if n != st.Size() {
		return errors.New("下载长度变化")
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	// Atomic create without replacing a file created after the initial check.
	return root.Link(tmp, item.local)
}
