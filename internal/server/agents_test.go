package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/wire"
)

var agentCtx = app.MarkdownOnly(ctx)

func wantStatus(t *testing.T, err error, status int, what string) {
	t.Helper()
	var appErr *app.Error
	if !errors.As(err, &appErr) || appErr.Status != status {
		t.Errorf("%s: %v, want status %d", what, err, status)
	}
}

func ptr[T any](v T) *T { return &v }

func onlyPost(t *testing.T, in *instance, c context.Context, url string) *app.Post {
	t.Helper()
	return must[*app.Thread](t)(in.app.Thread(c, url)).Post
}

func TestTranslation(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	must[*app.Connection](t)(alice.app.Follow(ctx, "bob.test", nil))
	post := must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "潮が引いた", Title: "潮"}))
	quoting := must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "see", Refs: []wire.Ref{{Rel: "quote", URL: post.URL}}}))
	w.settle()

	translate := func(from string) error {
		return alice.app.Annotate(agentCtx, []app.AnnotationInput{{URL: post.URL,
			Translation: &app.TranslationInput{From: from, Title: "Tide", Content: "The tide is **out**"}}})
	}
	wantStatus(t, translate("ja"), http.StatusBadRequest, "translating before the languages are known")
	must[app.ReadLanguages](t)(alice.app.SetLanguages(ctx, []string{"en", "zh-CN"}))
	wantStatus(t, translate("zh"), http.StatusBadRequest, "translating what the owner reads")
	wantStatus(t, translate(""), http.StatusBadRequest, "translating without the language")
	check(t, translate("ja"))

	got := onlyPost(t, alice, ctx, post.URL)
	if got.Annotation == nil || got.Annotation.Translation == nil || !strings.Contains(got.Annotation.Translation.HTML, "<strong>out</strong>") || got.Content != "潮が引いた" {
		t.Fatalf("the owner gets %+v", got.Annotation)
	}
	if q := onlyPost(t, alice, ctx, quoting.URL).Quotes; len(q) != 1 || q[0].Post == nil || q[0].Post.Translation == nil {
		t.Errorf("the quoted post is not translated: %+v", q)
	}
	if tr := onlyPost(t, alice, agentCtx, post.URL).Annotation.Translation; tr == nil || tr.From != "ja" || tr.Content != "" {
		t.Errorf("an agent gets %+v", tr)
	}

	// It serves only for the first language, and only while that is foreign.
	must[app.ReadLanguages](t)(alice.app.SetLanguages(ctx, []string{"de"}))
	if an := onlyPost(t, alice, ctx, post.URL).Annotation; an != nil {
		t.Errorf("with another first language: %+v", an)
	}
	must[app.ReadLanguages](t)(alice.app.SetLanguages(ctx, []string{"en", "ja"}))
	if an := onlyPost(t, alice, ctx, post.URL).Annotation; an != nil {
		t.Errorf("once the owner reads it: %+v", an)
	}
	must[app.ReadLanguages](t)(alice.app.SetLanguages(ctx, []string{"en"}))

	// Visitors of a page where the post shows get none of it.
	reply := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "nice", Refs: []wire.Ref{{Rel: "reply", URL: post.URL}, {Rel: "quote", URL: post.URL}}}))
	check(t, alice.app.Annotate(ctx, []app.AnnotationInput{{URL: post.URL, Note: ptr("secret note")}}))
	check(t, alice.app.SetFeedback(ctx, post.URL, "secret remark"))
	if p := onlyPost(t, alice, ctx, post.URL); p.AgentNote != "secret note" || p.Feedback != "secret remark" {
		t.Errorf("the owner gets the note %q and feedback %q", p.AgentNote, p.Feedback)
	}
	for _, public := range []any{
		must[*app.Thread](t)(alice.app.PublicThread(ctx, reply.URL)),
		must[*app.PostList](t)(alice.app.PublicTimeline(ctx, "", "", 0)),
	} {
		raw, _ := json.Marshal(public)
		for _, secret := range []string{"secret", "tide", "translation"} {
			if strings.Contains(strings.ToLower(string(raw)), secret) {
				t.Errorf("visitors get %q: %s", secret, raw)
			}
		}
	}

	// It goes with the rest of what the agent arranged, unlike the notes.
	check(t, alice.app.ClearCuration(ctx))
	if p := onlyPost(t, alice, ctx, post.URL); p.Annotation != nil || p.AgentNote != "secret note" {
		t.Errorf("after clearing: %+v, note %q", p.Annotation, p.AgentNote)
	}
	check(t, translate("ja"))

	// An edit puts an end to it and brings the post up again.
	check(t, alice.app.CheckInDone(ctx, app.CheckInDone{Timeline: true}))
	w.advance(time.Hour)
	must[*app.Post](t)(bob.app.UpdatePost(ctx, app.PostUpdate{URL: post.URL, Content: ptr("潮が満ちた")}))
	w.settle()
	if an := onlyPost(t, alice, ctx, post.URL).Annotation; an != nil {
		t.Errorf("after the edit: %+v", an)
	}
	if texts := timelineTexts(t, alice, app.TimelineQuery{New: true}); !contains(texts, "潮が満ちた") || contains(texts, "see") {
		t.Errorf("new after the edit: %q", texts)
	}
}

func TestCheckIn(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	// Bob wrote something long ago, before Alice followed him.
	must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "old", PublishedAt: w.clock().Add(-30 * 24 * time.Hour).Format(time.RFC3339)}))
	must[*app.Connection](t)(alice.app.Follow(ctx, "bob.test", nil))
	w.settle()
	in := must[*app.CheckIn](t)(alice.app.CheckIn(ctx))
	if in.Timeline.New != 0 || in.Languages.Confirmed {
		t.Errorf("at first: %+v", in)
	}
	first := in

	// What arrives late is new nevertheless.
	must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "from yesterday", PublishedAt: w.clock().Add(-20 * time.Hour).Format(time.RFC3339)}))
	for range 5 {
		must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "news"}))
	}
	w.settle()
	if in = must[*app.CheckIn](t)(alice.app.CheckIn(ctx)); in.Timeline.New != 6 {
		t.Errorf("with news: %+v", in.Timeline)
	}
	// An agent looking is not the owner looking.
	alice.call(t, "POST", "/api/timeline_get", bearer(alice.token(t)), `{}`)
	if must[*app.CheckIn](t)(alice.app.CheckIn(ctx)).Timeline.OwnerSeen != "" {
		t.Error("an agent counts as the owner")
	}
	alice.call(t, "POST", "/api/timeline_get", alice.ownerBrowser(t), `{}`)
	if in = must[*app.CheckIn](t)(alice.app.CheckIn(ctx)); in.Timeline.OwnerSeen == "" {
		t.Errorf("after the owner looked: %+v", in.Timeline)
	}
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "my own"}))
	// Handled as of an earlier time leaves the rest.
	check(t, alice.app.CheckInDone(ctx, app.CheckInDone{AsOf: first.Now, Timeline: true}))
	if texts := timelineTexts(t, alice, app.TimelineQuery{New: true}); len(texts) != 6 || !contains(texts, "from yesterday") {
		t.Errorf("new: %q", texts)
	}
	check(t, alice.app.CheckInDone(ctx, app.CheckInDone{AsOf: in.Now, Timeline: true}))
	if in = must[*app.CheckIn](t)(alice.app.CheckIn(ctx)); in.Timeline.New != 0 {
		t.Errorf("after going through it: %+v", in.Timeline)
	}

	post := must[*app.PostList](t)(bob.app.OwnPosts(ctx, "", "", 1)).Posts[0]
	check(t, alice.app.SetFeedback(ctx, post.URL, "less-like-this"))
	feedback := func(want string) int64 {
		t.Helper()
		list := must[*app.CheckIn](t)(alice.app.CheckIn(ctx)).Feedback
		if want == "" && len(list) == 0 {
			return 0
		}
		if len(list) != 1 || list[0].Note != want || list[0].Post == nil {
			t.Fatalf("feedback: %+v, want %q", list, want)
		}
		return list[0].ID
	}
	read := feedback("less-like-this")
	check(t, alice.app.SetFeedback(ctx, post.URL, "is this true?"))
	// Done with what was read before the change, which leaves the changed one.
	check(t, alice.app.CheckInDone(ctx, app.CheckInDone{Feedback: []int64{read}}))
	check(t, alice.app.CheckInDone(ctx, app.CheckInDone{Feedback: []int64{feedback("is this true?")}}))
	feedback("")
	check(t, alice.app.SetFeedback(ctx, post.URL, "more-like-this"))
	check(t, alice.app.SetFeedback(ctx, post.URL, ""))
	feedback("")

	memory := must[*app.Memory](t)(alice.app.SetMemory(ctx, "likes tides", 0))
	_, err := alice.app.SetMemory(ctx, "likes boats", 0)
	wantStatus(t, err, http.StatusConflict, "writing the memory from an old version")
	memory = must[*app.Memory](t)(alice.app.SetMemory(ctx, "likes tides and boats", memory.Version))
	if got := alice.app.Memory(ctx); got.Text != "likes tides and boats" || got.Version != 2 || got != *memory {
		t.Errorf("memory: %+v", got)
	}
}
