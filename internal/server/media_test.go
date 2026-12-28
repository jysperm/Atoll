package server

import (
	"bytes"
	"image"
	"image/png"
	"testing"

	"github.com/jysperm/Atoll/internal/app"
)

func TestDescribeMedia(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", new(false)))
	var picture bytes.Buffer
	check(t, png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 8, 8))))
	upload := func(alt string) string {
		return must[*app.Media](t)(alice.app.SaveMedia(ctx, bytes.NewReader(picture.Bytes()), alt)).ID
	}
	first, second := upload("as uploaded"), upload("left alone")

	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{
		Content: "two pictures", Media: []string{first, second}, Alts: map[string]string{first: " a reef "}}))
	other := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "one again", Media: []string{first}}))
	want := func(when, url string, alts ...string) {
		t.Helper()
		w.settle()
		for _, in := range []*instance{alice, bob} {
			got := must[*app.Thread](t)(in.app.Thread(ctx, url)).Post
			if len(got.Media) != len(alts) {
				t.Fatalf("%s: %d attachments, want %d", when, len(got.Media), len(alts))
			}
			for i, alt := range alts {
				if got.Media[i].Alt != alt {
					t.Errorf("%s: attachment %d is described as %q, want %q", when, i, got.Media[i].Alt, alt)
				}
			}
		}
	}
	want("published", post.URL, "a reef", "left alone")

	must[*app.Post](t)(alice.app.UpdatePost(ctx, app.PostUpdate{URL: post.URL, Alts: map[string]string{first: "a reef at dawn", second: ""}}))
	want("described again", post.URL, "a reef at dawn", "")
	want("in the other post", other.URL, "a reef at dawn")

	content := "still two pictures"
	must[*app.Post](t)(alice.app.UpdatePost(ctx, app.PostUpdate{URL: post.URL, Content: &content}))
	want("text edited", post.URL, "a reef at dawn", "")

	if _, err := alice.app.UpdatePost(ctx, app.PostUpdate{URL: other.URL, Alts: map[string]string{second: "x"}}); err == nil {
		t.Error("described a file that is not attached")
	}
}
