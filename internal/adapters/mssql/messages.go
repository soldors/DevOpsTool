package mssql

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/golang-sql/sqlexp"

	"opstool/internal/core"
)

const maxServerMessages = 200

// mssqlMessageCapture drains go-mssqldb's sqlexp.ReturnMessage queue while
// rows are being read. The driver only enables its message-queue query path
// when this value is passed as a query argument; it is also how non-fatal
// PRINT and informational server messages become available to database/sql
// callers without changing the normal *sql.Rows read path.
type mssqlMessageCapture struct {
	retmsg *sqlexp.ReturnMessage
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	once   sync.Once
	mu     sync.Mutex
	msgs   []string
}

func newMSSQLMessageCapture() *mssqlMessageCapture {
	return &mssqlMessageCapture{retmsg: &sqlexp.ReturnMessage{}}
}

func (c *mssqlMessageCapture) argument() any { return c.retmsg }

func (c *mssqlMessageCapture) start(parent context.Context) {
	c.ctx, c.cancel = context.WithCancel(parent)
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		for {
			if c.ctx.Err() != nil {
				return
			}
			msg := c.retmsg.Message(c.ctx)
			switch m := msg.(type) {
			case sqlexp.MsgNotice:
				if m.Message != nil {
					c.add(m.Message.String())
				}
			case sqlexp.MsgError:
				if m.Error != nil {
					c.add(m.Error.Error())
				}
			}
		}
	}()
}

func (c *mssqlMessageCapture) add(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	c.mu.Lock()
	if len(c.msgs) < maxServerMessages {
		c.msgs = append(c.msgs, text)
	}
	c.mu.Unlock()
}

// finish stops draining and returns a copy of the collected messages.
func (c *mssqlMessageCapture) finish() []string {
	c.once.Do(func() {
		if c.cancel != nil {
			c.cancel()
		}
		c.wg.Wait()
	})
	c.drainQueued()
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.msgs...)
}

// drainQueued picks up messages that were enqueued just before the reader
// stopped. Message has no non-blocking form, so poll with a very short
// deadline until every message is collected.
func (c *mssqlMessageCapture) drainQueued() {
	idleUntil := time.Now().Add(time.Millisecond)
	for time.Now().Before(idleUntil) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
		msg := c.retmsg.Message(ctx)
		cancel()
		switch m := msg.(type) {
		case sqlexp.MsgNotice:
			if m.Message != nil {
				c.add(m.Message.String())
				idleUntil = time.Now().Add(time.Millisecond)
			}
		case sqlexp.MsgError:
			if m.Error != nil {
				c.add(m.Error.Error())
				idleUntil = time.Now().Add(time.Millisecond)
			}
		}
	}
}

func (c *mssqlMessageCapture) stop() {
	c.once.Do(func() {
		if c.cancel != nil {
			c.cancel()
		}
		c.wg.Wait()
	})
}

func sanitizeServerMessages(messages []string, secrets core.Secrets) []string {
	out := make([]string, 0, min(len(messages), maxServerMessages))
	for _, msg := range messages {
		msg = strings.TrimSpace(core.Scrub(msg, map[string]string(secrets)))
		if msg == "" {
			continue
		}
		out = append(out, msg)
		if len(out) == maxServerMessages {
			break
		}
	}
	return out
}
