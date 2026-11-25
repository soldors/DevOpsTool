package export

import (
	"bufio"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"opstool/internal/core"
)

func TestV33C3511TempStages(t *testing.T) {
	t.Run("C3511", func(t *testing.T) {
		v33StageFailure(t, snap([][]string{{"new"}}, core.Column{Name: "value"}), func(service *Service, stages *[]string) {
			service.createTemp = func(string, string) (*os.File, error) {
				*stages = append(*stages, "create")
				return nil, errors.New("inject: create failed")
			}
		}, "export.temp", []string{"create"})
	})
	t.Run("C3512", func(t *testing.T) {
		large := strings.Repeat("x", 128<<10)
		v33StageFailure(t, snap([][]string{{large}}, core.Column{Name: "value"}), func(service *Service, stages *[]string) {
			service.createTemp = func(dir, pattern string) (*os.File, error) {
				*stages = append(*stages, "create")
				file, err := os.CreateTemp(dir, pattern)
				if err != nil {
					return nil, err
				}
				name := file.Name()
				if err := file.Close(); err != nil {
					return nil, err
				}
				return os.OpenFile(name, os.O_RDONLY, 0)
			}
			service.flushWriter = func(*bufio.Writer) error {
				*stages = append(*stages, "flush")
				return nil
			}
		}, "export.write", []string{"create"})
	})
	t.Run("C3513", func(t *testing.T) {
		v33StageFailure(t, snap([][]string{{"new"}}, core.Column{Name: "value"}), func(service *Service, stages *[]string) {
			v33RecordCreate(service, stages)
			service.flushWriter = func(*bufio.Writer) error {
				*stages = append(*stages, "flush")
				return errors.New("inject: flush failed")
			}
		}, "export.flush", []string{"create", "flush"})
	})
	t.Run("C3514", func(t *testing.T) {
		v33StageFailure(t, snap([][]string{{"new"}}, core.Column{Name: "value"}), func(service *Service, stages *[]string) {
			v33RecordCreate(service, stages)
			service.syncFile = func(*os.File) error {
				*stages = append(*stages, "sync")
				return errors.New("inject: sync failed")
			}
		}, "export.sync", []string{"create", "sync"})
	})
	t.Run("C3515", func(t *testing.T) {
		v33StageFailure(t, snap([][]string{{"new"}}, core.Column{Name: "value"}), func(service *Service, stages *[]string) {
			v33RecordCreate(service, stages)
			service.closeFile = func(file *os.File) error {
				*stages = append(*stages, "close")
				_ = file.Close()
				return errors.New("inject: close failed")
			}
		}, "export.close", []string{"create", "close"})
	})
}

func v33StageFailure(t *testing.T, snapshot *core.ResultSnapshot, configure func(*Service, *[]string), wantOp string, wantStages []string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "out.csv")
	before := c5WriteOldTarget(t, path)
	service, events := c9NewService()
	stages := []string{}
	configure(service, &stages)
	_, err := service.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snapshot, IncludeHeader: true})
	service.Close()
	if !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("stage error = %v, want storage", err)
	}
	event := c9Terminal(t, events, c2OnlyTerminalID(t, events))
	if event.State != "failed" || !core.IsKind(event.Err, core.ErrStorage) || event.Err.Op != wantOp {
		t.Fatalf("stage terminal = %+v, want op=%s", event, wantOp)
	}
	if !reflect.DeepEqual(stages, wantStages) {
		t.Fatalf("stages = %v, want %v", stages, wantStages)
	}
	c5AssertOldTarget(t, path, before)
	c5AssertNoPart(t, dir)
}

func v33RecordCreate(service *Service, stages *[]string) {
	create := service.createTemp
	service.createTemp = func(dir, pattern string) (*os.File, error) {
		*stages = append(*stages, "create")
		return create(dir, pattern)
	}
}
