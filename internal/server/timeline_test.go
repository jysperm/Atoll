package server

import (
	"testing"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/wire"
)

func reply(t *testing.T, w *world, in *instance, to, text string) *app.Post {
	t.Helper()
	p := must[*app.Post](t)(in.app.CreatePost(ctx, app.PostInput{Content: text, Refs: []wire.Ref{{Rel: "reply", URL: to}}}))
	w.settle()
	return p
}

// outline writes each entry as "parent < post > reply > reply".
func outline(entries []app.TimelineEntry) []string {
	var out []string
	for _, e := range entries {
		if e.Stack != nil {
			out = append(out, "["+e.Stack.Title+"]")
			continue
		}
		s := e.Post.Content
		if e.Post.ReplyTo != nil {
			s = e.Post.ReplyTo.Content + " < " + s
		}
		for _, r := range e.Post.TopReplies {
			s += " > " + r.Content
		}
		out = append(out, s)
	}
	return out
}

func wantOutline(t *testing.T, in *instance, view string, want ...string) {
	t.Helper()
	got := outline(must[*app.Timeline](t)(in.app.Timeline(ctx, app.TimelineQuery{View: view})).Entries)
	if len(got) != len(want) {
		t.Errorf("%s timeline = %q, want %q", view, got, want)
		return
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%s timeline = %q, want %q", view, got, want)
			return
		}
	}
}

func TestRepliesOnTheTimeline(t *testing.T) {
	w := newWorld(t, "reader", "alice", "bob", "stranger")
	reader, alice, bob, stranger := w.get("reader"), w.get("alice"), w.get("bob"), w.get("stranger")
	follow(t, w, "reader>alice", "reader>bob")

	unknown := must[*app.Post](t)(stranger.app.CreatePost(ctx, app.PostInput{Content: "question"}))
	reply(t, w, bob, unknown.URL, "answer")
	root := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "root"}))
	w.settle()
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "between"}))
	w.settle()
	first := reply(t, w, bob, root.URL, "first")

	// The reply to someone the reader does not follow comes with what it
	// answers; the one to Alice is shown under her post, once.
	wantOutline(t, reader, "curated", "root > first", "between", "question < answer")
	wantOutline(t, reader, "chronological", "root < first", "between", "root", "question < answer")

	reply(t, w, bob, root.URL, "second")
	wantOutline(t, reader, "curated", "root > first > second", "between", "question < answer")
	nested := reply(t, w, alice, first.URL, "nested")
	wantOutline(t, reader, "curated", "root > first > nested", "between", "question < answer")

	// The agent can choose others, or none.
	must[*app.Thread](t)(reader.app.Thread(ctx, nested.URL))
	check(t, reader.app.Annotate(ctx, []app.AnnotationInput{{URL: root.URL, Replies: &[]string{nested.URL}}}))
	wantOutline(t, reader, "curated", "root > nested", "between", "question < answer")
	check(t, reader.app.Annotate(ctx, []app.AnnotationInput{{URL: root.URL, Replies: &[]string{}}}))
	wantOutline(t, reader, "curated", "between", "root", "question < answer")
}

func TestThreadShowsTwoLevels(t *testing.T) {
	w := newWorld(t, "reader", "alice", "bob")
	reader, alice, bob := w.get("reader"), w.get("alice"), w.get("bob")
	root := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "root"}))
	first := reply(t, w, bob, root.URL, "first")
	for _, text := range []string{"one", "two", "three"} {
		reply(t, w, alice, first.URL, text)
	}
	for _, in := range []*instance{reader, alice, bob} {
		thread := must[*app.Thread](t)(in.app.Thread(ctx, root.URL))
		if len(thread.Replies) != 1 || thread.Replies[0].Post == nil {
			t.Fatalf("%s sees replies %+v", in.domain, thread.Replies)
		}
		r := thread.Replies[0]
		if len(r.Replies) != 2 || r.Replies[0].Content != "one" || r.Replies[1].Content != "two" || r.More != 1 {
			t.Errorf("%s sees under the reply %+v and %d more", in.domain, r.Replies, r.More)
		}
	}
	visitor := must[*app.Thread](t)(alice.app.PublicThread(ctx, root.URL))
	if len(visitor.Replies) != 1 || len(visitor.Replies[0].Replies) != 2 {
		t.Errorf("a visitor sees %+v", visitor.Replies)
	}
}

func TestOwnPostsAndReplies(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	post := must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "bob's"}))
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "alice's"}))
	follow(t, w, "alice>bob")
	reply(t, w, alice, post.URL, "a reply")
	for only, want := range map[string]string{"posts": "alice's", "replies": "a reply"} {
		for _, list := range []*app.PostList{
			must[*app.PostList](t)(alice.app.OwnPosts(ctx, only, "", 0)),
			must[*app.PostList](t)(alice.app.PublicTimeline(ctx, only, "", 0)),
		} {
			if len(list.Posts) != 1 || list.Posts[0].Content != want {
				t.Errorf("only %s = %+v", only, list.Posts)
			} else if only == "replies" && (list.Posts[0].ReplyTo == nil || list.Posts[0].ReplyTo.Content != "bob's") {
				t.Error("a reply is listed without what it replies to")
			}
		}
	}
}

func TestTopics(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "hello"}))
	must[*app.Topics](t)(alice.app.SetTopics(ctx, []app.TopicInput{{Summary: "People say hello.", Items: []string{post.URL}}}))
	topics := must[*app.Topics](t)(alice.app.Topics(ctx))
	if len(topics.Topics) != 1 || len(topics.Topics[0].Posts) != 1 || topics.UpdatedAt != wire.FormatTime(w.clock().UnixMilli()) {
		t.Errorf("topics = %+v", topics)
	}
	if _, err := alice.app.SetTopics(ctx, []app.TopicInput{{Summary: "Nothing.", Items: []string{"https://alice.test/posts/none"}}}); err == nil {
		t.Error("a topic about a missing post was accepted")
	}
	check(t, alice.app.DeletePost(ctx, post.URL))
	if topics := must[*app.Topics](t)(alice.app.Topics(ctx)); len(topics.Topics) != 0 {
		t.Errorf("a topic with nothing left to show remains: %+v", topics.Topics)
	}
}
