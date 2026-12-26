package server

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jysperm/Atoll/internal/app"
)

// A read that holds one database connection while it asks for another blocks
// everything once enough of them run at the same time.
func TestManyReadsAtOnce(t *testing.T) {
	alice := newWorld(t, "alice").get("alice")
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "x"}))
	limited, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	var failed atomic.Int32
	for range 64 {
		wg.Go(func() {
			for range 40 {
				if _, err := alice.app.OwnPosts(limited, "", "", 0); err != nil {
					failed.Add(1)
					return
				}
			}
		})
	}
	wg.Wait()
	if n := failed.Load(); n > 0 {
		t.Errorf("%d of 64 readers did not get through", n)
	}
}
