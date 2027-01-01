package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/wire"
)

var agentCtx = app.ByAgent(app.MarkdownOnly(ctx))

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
	check(t, alice.app.Annotate(agentCtx, []app.AnnotationInput{{URL: quoting.URL, Translation: &app.TranslationInput{From: "ja", Content: "Look here"}}}))
	for _, words := range []string{"tide out", "look here"} {
		if n := len(must[*app.PostList](t)(alice.app.Search(ctx, app.SearchQuery{Query: words})).Posts); n != 1 {
			t.Errorf("%q finds %d translated posts, want 1", words, n)
		}
	}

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

func TestSearch(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	must[*app.Connection](t)(alice.app.Follow(ctx, "bob.test", nil))
	must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "清迈的雨季 ÉTÉ"}))
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "雨季 plans", Audience: "self"}))
	gone := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "雨季 mistake"}))
	check(t, alice.app.DeletePost(ctx, gone.URL))
	w.settle()
	for _, c := range []struct {
		q    app.SearchQuery
		want int
	}{
		{app.SearchQuery{Query: "雨季"}, 2}, {app.SearchQuery{Query: "雨季", Scope: "own"}, 1},
		{app.SearchQuery{Query: "雨季", From: "bob.test"}, 1}, {app.SearchQuery{Query: "雨季", From: "bob.test", Scope: "own"}, 0},
		{app.SearchQuery{Query: "été 清迈"}, 1}, {app.SearchQuery{Query: "清迈 plans"}, 0}, {app.SearchQuery{Query: "100%"}, 0},
	} {
		if got := must[*app.PostList](t)(alice.app.Search(ctx, c.q)); len(got.Posts) != c.want {
			t.Errorf("%+v finds %d posts, want %d", c.q, len(got.Posts), c.want)
		}
	}
	page := must[*app.PostList](t)(alice.app.Search(ctx, app.SearchQuery{Query: "雨季", Limit: 1}))
	next := must[*app.PostList](t)(alice.app.Search(ctx, app.SearchQuery{Query: "雨季", Limit: 1, Before: page.Next}))
	if len(next.Posts) != 1 || next.Posts[0].URL == page.Posts[0].URL || next.Next != "" {
		t.Errorf("the second page: %+v", next)
	}
	_, err := alice.app.Search(ctx, app.SearchQuery{Query: " "})
	wantStatus(t, err, http.StatusBadRequest, "an empty query")
}

func TestOnlyMe(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	must[*app.Connection](t)(alice.app.Follow(ctx, "bob.test", nil))
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", nil))
	target := must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "hello"}))
	w.settle()
	w.requests = nil
	diary := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "about @bob.test", Audience: "self",
		Refs: []wire.Ref{{Rel: "reply", URL: target.URL}}}))
	must[*app.Post](t)(alice.app.UpdatePost(ctx, app.PostUpdate{URL: diary.URL, Content: ptr("more about @bob.test")}))
	alice.app.ProcessOutbox(ctx)
	for _, r := range w.requests {
		if strings.HasPrefix(r, "POST bob.test") {
			t.Errorf("bob was told: %s", r)
		}
	}
	w.settle()
	if diary.Visibility != "restricted" || diary.Audience.Kind != "self" {
		t.Errorf("the post is %s, %+v", diary.Visibility, diary.Audience)
	}
	if res := w.fetch("GET", byID(diary.URL), "", ""); res.StatusCode != http.StatusNotFound {
		t.Errorf("a visitor gets %d", res.StatusCode)
	}
	if texts := timelineTexts(t, bob, app.TimelineQuery{}); len(texts) != 1 {
		t.Errorf("bob has %q", texts)
	}
	if n := must[*app.NotificationList](t)(bob.app.Notifications(ctx, "", 0)); len(n.Notifications) != 1 {
		t.Errorf("bob was notified: %+v", n.Notifications)
	}
	if texts := timelineTexts(t, alice, app.TimelineQuery{}); !contains(texts, "more about @bob.test") {
		t.Errorf("alice has %q", texts)
	}
	shown := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "hello yourself", Refs: []wire.Ref{{Rel: "reply", URL: target.URL}}}))
	if c := must[*app.Thread](t)(alice.app.PublicThread(ctx, shown.URL)).Ancestors[0].Counts; c == nil || c.Replies != 1 {
		t.Errorf("visitors are told of %+v replies, want the public one", c)
	}
	check(t, alice.app.DeletePost(ctx, shown.URL))
	w.settle()
	reply := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "again", Refs: []wire.Ref{{Rel: "reply", URL: diary.URL}}}))
	if reply.Audience.Kind != "self" {
		t.Errorf("a reply to it is for %s", reply.Audience.Kind)
	}

	// Published after all, and then taken back.
	must[*app.Post](t)(alice.app.UpdatePost(ctx, app.PostUpdate{URL: diary.URL, Audience: ptr("public")}))
	w.settle()
	replies := func() int { return len(must[*app.Thread](t)(bob.app.Thread(ctx, target.URL)).Replies) }
	if replies() != 1 {
		t.Error("bob does not have the reply that was made public")
	}
	must[*app.Post](t)(alice.app.UpdatePost(ctx, app.PostUpdate{URL: diary.URL, Audience: ptr("self")}))
	w.settle()
	if replies() != 0 {
		t.Error("bob still lists the reply that was taken back")
	}
}

func TestAgentReply(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")
	post := func(in *instance, input app.PostInput) *app.Post {
		t.Helper()
		p := must[*app.Post](t)(in.app.CreatePost(ctx, input))
		w.settle()
		return p
	}
	reply := func(in *instance, to, text string, input app.PostInput) *app.Post {
		t.Helper()
		input.Content, input.Refs = text, []wire.Ref{{Rel: "reply", URL: to}}
		return post(in, input)
	}
	answer := func(in *instance, to, text string, review bool) (*app.AgentReply, error) {
		t.Helper()
		out, err := in.app.AgentReply(agentCtx, app.AgentReplyInput{URL: to, Content: text, AssistedBy: "Claude", Review: review})
		w.settle()
		return out, err
	}
	forYou := func(in *instance, want ...string) {
		t.Helper()
		got := []string{}
		for _, p := range must[*app.CheckIn](t)(in.app.CheckIn(agentCtx)).ForYou {
			got = append(got, p.Why+" "+p.Content)
		}
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("waiting for the agent: %q, want %q", got, want)
		}
	}
	drafts := func(in *instance) []*app.AgentDraft {
		t.Helper()
		return must[[]*app.AgentDraft](t)(in.app.AgentDrafts(ctx))
	}
	kinds := func(in *instance) string {
		t.Helper()
		var out []string
		for _, n := range must[*app.NotificationList](t)(in.app.Notifications(ctx, "", 0)).Notifications {
			out = append(out, n.Kind)
		}
		return strings.Join(out, " ")
	}

	_, err := alice.app.CreatePost(ctx, app.PostInput{Content: "anyone?", Agents: "ask"})
	wantStatus(t, err, http.StatusBadRequest, "asking nobody's agent")

	question := post(alice, app.PostInput{Content: "@bob.test where do you dive?", Audience: "direct", To: []string{"bob.test"}, Agents: "ask"})
	if got := onlyPost(t, bob, ctx, question.URL); got.Agents != "ask" {
		t.Fatalf("bob gets %+v", got)
	}
	// Until bob says so, nothing is up to his agent.
	if must[*app.PersonProfile](t)(alice.app.PersonProfile(ctx, "bob.test")).AgentAnswers {
		t.Error("bob's agent answers by default")
	}
	forYou(bob)
	_, err = answer(bob, question.URL, "Koh Tao", true)
	wantStatus(t, err, http.StatusForbidden, "answering who cannot ask")
	asked := func(in *instance) string {
		t.Helper()
		return must[*app.NotificationList](t)(in.app.Notifications(ctx, "", 1)).Notifications[0].Agents
	}
	if got := asked(bob); got != "" {
		t.Errorf("bob is told that his agent was asked, which nobody can: %q", got)
	}

	_, err = bob.app.SetAgentSettings(ctx, app.AgentSettingsUpdate{Answers: &app.Audience{Kind: "friends"}})
	wantStatus(t, err, http.StatusBadRequest, "an unknown audience")
	must[app.AgentSettings](t)(bob.app.SetAgentSettings(ctx, app.AgentSettingsUpdate{
		Answers: &app.Audience{Kind: "direct", To: []string{"alice.test"}}, Note: ptr("Within minutes.")}))
	if p := must[*app.PersonProfile](t)(alice.app.PersonProfile(ctx, "bob.test")); !p.AgentAnswers || p.AgentNote != "Within minutes." {
		t.Errorf("alice learns %+v", p)
	}
	if must[*app.PersonProfile](t)(carol.app.PersonProfile(ctx, "bob.test")).AgentAnswers {
		t.Error("carol is told that bob's agent answers her")
	}
	if answers, note := bob.app.PublicAgent(ctx); answers || note != "" {
		t.Error("visitors are told that bob's agent answers them")
	}
	forYou(bob, "asked @bob.test where do you dive?")
	if got := asked(bob); got != "ask" {
		t.Errorf("bob is told %q of the question", got)
	}

	// The answer waits for bob, who changes it.
	if got := must[*app.AgentReply](t)(answer(bob, question.URL, "Koh Tao", false)); got.Status != "review" || got.Post != nil {
		t.Fatalf("the answer is %+v", got)
	}
	forYou(bob)
	if d := drafts(bob); len(d) != 1 || d[0].Content != "Koh Tao" || d[0].Post.URL != question.URL || kinds(bob) != "agent_draft mention" {
		t.Fatalf("bob has %+v, notified of %s", d, kinds(bob))
	}
	if kinds(alice) != "" {
		t.Fatal("alice got an answer that bob has not approved")
	}
	first := must[*app.Post](t)(bob.app.SendDraft(ctx, question.URL, "Koh Tao, mostly"))
	w.settle()
	if len(drafts(bob)) != 0 || kinds(bob) != "mention" {
		t.Errorf("after sending bob has %+v, %s", drafts(bob), kinds(bob))
	}
	learned := func(want ...app.ReviewedAnswer) {
		t.Helper()
		if got := must[*app.Chat](t)(bob.app.Chat(agentCtx, question.URL)).Reviewed; !slices.Equal(got, want) {
			t.Errorf("bob's agent learns %+v, want %+v", got, want)
		}
	}
	changed := app.ReviewedAnswer{URL: question.URL, Proposed: "Koh Tao", Outcome: "changed"}
	learned(changed)
	if got := onlyPost(t, alice, ctx, first.URL); got.Content != "Koh Tao, mostly" || got.AssistedBy != "Claude" || got.Visibility != "restricted" {
		t.Errorf("alice gets %+v", got)
	}
	_, err = answer(bob, question.URL, "again", false)
	wantStatus(t, err, http.StatusConflict, "answering twice")
	// Alice asked herself, so her agent has nothing to go on with.
	forYou(alice)

	// Nothing has to be said again further down, and trusted people get an answer at once.
	must[app.AgentSettings](t)(bob.app.SetAgentSettings(ctx, app.AgentSettingsUpdate{Unreviewed: &app.Audience{Kind: "public"}}))
	more := reply(alice, first.URL, "And in winter?", app.PostInput{})
	forYou(bob, "asked And in winter?")
	if got := must[*app.AgentReply](t)(answer(bob, more.URL, "Not sure", true)); got.Status != "review" {
		t.Errorf("a review the agent asked for: %+v", got)
	}
	check(t, bob.app.CheckInDone(ctx, app.CheckInDone{Left: []string{more.URL}}))
	if len(drafts(bob)) != 1 {
		t.Error("leaving a post dropped its draft")
	}
	check(t, bob.app.DiscardDraft(ctx, more.URL))
	wantStatus(t, bob.app.DiscardDraft(ctx, more.URL), http.StatusNotFound, "discarding twice")
	forYou(bob)
	learned(changed, app.ReviewedAnswer{URL: more.URL, Proposed: "Not sure", Outcome: "discarded"})
	if got := must[*app.AgentReply](t)(answer(bob, more.URL, "Not in winter", false)); got.Status != "sent" || got.Post.Audience.To[0] != "alice.test" {
		t.Errorf("without review: %+v", got)
	}

	// Going on after one's own message reaches the other side as well.
	own := reply(alice, more.URL, "Thanks!", app.PostInput{})
	forYou(bob, "asked Thanks!")
	check(t, bob.app.CheckInDone(ctx, app.CheckInDone{Left: []string{own.URL}}))
	forYou(bob)

	// Alice wants bob himself, and only she can change that.
	stop := reply(alice, own.URL, "Bob, are you there?", app.PostInput{Agents: "none"})
	forYou(bob)
	_, err = answer(bob, stop.URL, "He is not", false)
	wantStatus(t, err, http.StatusForbidden, "answering who wants the person")
	himself := reply(bob, stop.URL, "Yes!", app.PostInput{Agents: ""})
	again := reply(bob, himself.URL, "Or ask her agent", app.PostInput{Agents: "ask"})
	must[app.AgentSettings](t)(alice.app.SetAgentSettings(ctx, app.AgentSettingsUpdate{Answers: &app.Audience{Kind: "public"}}))
	forYou(alice)
	_, err = answer(alice, again.URL, "hi", false)
	wantStatus(t, err, http.StatusForbidden, "an agent on the side of who wanted people only")
	back := reply(alice, again.URL, "@bob.test agents again, please", app.PostInput{Agents: "ask"})
	forYou(bob, "asked @bob.test agents again, please")
	check(t, alice.app.DeletePost(ctx, back.URL))
	w.settle()
	forYou(bob)

	// Without a word about agents a post is meant for people, but bob can have
	// his agent answer.
	plain := post(alice, app.PostInput{Content: "@bob.test nice boat"})
	forYou(bob)
	if got := must[*app.AgentReply](t)(answer(bob, plain.URL, "Thank you", false)); got.Status != "sent" || got.Post.Visibility != "public" {
		t.Errorf("answering a post for people: %+v", got)
	}
	// What someone else said is not said by those who join in.
	open := post(alice, app.PostInput{Content: "@bob.test which knot is this?", Agents: "ask"})
	must[app.AgentSettings](t)(bob.app.SetAgentSettings(ctx, app.AgentSettingsUpdate{Answers: &app.Audience{Kind: "public"}}))
	knot := must[*app.AgentReply](t)(answer(bob, open.URL, "A bowline", false)).Post
	reply(carol, knot.URL, "Really?", app.PostInput{})
	forYou(bob)
}

// What the owner does with replies of their own decides whether a question
// still waits for their agent.
func TestAnswersTakenBack(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	everyone := &app.Audience{Kind: "public"}
	ask := func(text string) string {
		t.Helper()
		q := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "@bob.test " + text, Agents: "ask"}))
		w.settle()
		return q.URL
	}
	answer := func(url string) *app.AgentReply {
		t.Helper()
		return must[*app.AgentReply](t)(bob.app.AgentReply(agentCtx, app.AgentReplyInput{URL: url, Content: "Koh Tao"}))
	}
	state := func(when string, waiting, drafts int) {
		t.Helper()
		w.settle()
		if n := len(must[*app.CheckIn](t)(bob.app.CheckIn(agentCtx)).ForYou); n != waiting {
			t.Errorf("%s: %d posts wait for the agent, want %d", when, n, waiting)
		}
		if n := len(must[[]*app.AgentDraft](t)(bob.app.AgentDrafts(ctx))); n != drafts {
			t.Errorf("%s: %d drafts, want %d", when, n, drafts)
		}
	}
	must[app.AgentSettings](t)(bob.app.SetAgentSettings(ctx, app.AgentSettingsUpdate{Answers: everyone, Unreviewed: everyone}))

	sent := answer(ask("where?")).Post
	check(t, bob.app.DeletePost(ctx, sent.URL))
	state("the owner deleted the answer", 0, 0)
	hidden := answer(ask("when?")).Post
	must[*app.Post](t)(bob.app.UpdatePost(ctx, app.PostUpdate{URL: hidden.URL, Audience: ptr("self")}))
	state("the owner kept the answer to themselves", 0, 0)

	must[app.AgentSettings](t)(bob.app.SetAgentSettings(ctx, app.AgentSettingsUpdate{Unreviewed: &app.Audience{Kind: "nobody"}}))
	question := ask("how deep?")
	note := must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "look this up", Audience: "self",
		Refs: []wire.Ref{{Rel: "reply", URL: question}}}))
	state("a note is no answer", 1, 0)
	if got := answer(question); got.Status != "review" {
		t.Errorf("answering beside a note: %+v", got)
	}
	state("a draft beside a note", 0, 1)
	must[*app.Post](t)(bob.app.UpdatePost(ctx, app.PostUpdate{URL: note.URL, Content: ptr("30 metres"), Audience: ptr("public")}))
	state("the note became the answer", 0, 0)
}

// With agents turned off from acting on their own, what they have arranged stays
// and everything they would do unasked is gone.
func TestAgentsOnlyWhenTold(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	everyone := &app.Audience{Kind: "public"}
	must[app.AgentSettings](t)(bob.app.SetAgentSettings(ctx, app.AgentSettingsUpdate{Answers: everyone, Unreviewed: everyone}))
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", nil))
	ask := func(text string) *app.Post {
		t.Helper()
		p := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "@bob.test " + text, Agents: "ask"}))
		w.settle()
		return p
	}
	reply := func(p *app.Post, review bool) error {
		t.Helper()
		_, err := bob.app.AgentReply(agentCtx, app.AgentReplyInput{URL: p.URL, Content: "at the pier", Review: review})
		return err
	}
	answers := func() bool {
		t.Helper()
		_, body := bob.call(t, "POST", "/api/public_profile", nil, `{}`)
		return strings.Contains(body, `"agent_answers":true`)
	}
	draft, waiting := ask("where do you dive?"), ask("and when?")
	check(t, reply(draft, true))
	check(t, bob.app.Annotate(agentCtx, []app.AnnotationInput{{URL: draft.URL, Emphasis: ptr("highlight")}}))
	if !answers() {
		t.Fatal("visitors are not told that bob's agent answers")
	}

	must[app.AgentSettings](t)(bob.app.SetAgentSettings(ctx, app.AgentSettingsUpdate{Proactive: ptr(false)}))
	if answers() {
		t.Error("visitors are still told that bob's agent answers")
	}
	wantStatus(t, reply(waiting, false), http.StatusForbidden, "answering while turned off")
	for _, n := range must[*app.NotificationList](t)(bob.app.Notifications(ctx, "", 0)).Notifications {
		if n.Agents != "" {
			t.Errorf("a %s is marked %q, want an ordinary mention", n.Kind, n.Agents)
		}
	}
	if n := len(must[*app.CheckIn](t)(bob.app.CheckIn(agentCtx)).ForYou); n != 0 {
		t.Errorf("%d posts wait for an agent, want none", n)
	}
	if got := onlyPost(t, bob, ctx, draft.URL); got.Annotation == nil || got.Annotation.Emphasis != "highlight" {
		t.Errorf("the highlight is gone: %+v", got.Annotation)
	}
	if n := len(must[[]*app.AgentDraft](t)(bob.app.AgentDrafts(ctx))); n != 1 {
		t.Errorf("%d answers wait for review, want 1", n)
	}

	session := connectMCP(t, bob)
	if text := session.InitializeResult().Instructions; strings.Contains(text, "check_in") {
		t.Error("the instructions still ask to check in")
	}
	offered := map[string]bool{}
	for _, tool := range must[*mcp.ListToolsResult](t)(session.ListTools(ctx, nil)).Tools {
		offered[tool.Name] = true
	}
	for name, want := range map[string]bool{"post_create": true, "search": true, "languages_set": true, "agent_settings_set": true,
		"check_in": false, "memory_set": false, "curation_annotate": false, "agent_reply": false, "agent_draft_send": false} {
		if offered[name] != want {
			t.Errorf("tool %s offered: %v, want %v", name, offered[name], want)
		}
	}
	result := must[*mcp.CallToolResult](t)(session.CallTool(ctx, &mcp.CallToolParams{Name: "check_in", Arguments: map[string]any{}}))
	if text, ok := result.Content[0].(*mcp.TextContent); !result.IsError || !ok || !strings.Contains(text.Text, "turned off") {
		t.Errorf("a tool that is turned off answers %+v", result.Content[0])
	}

	// The same connection can turn it on again, and nothing was lost.
	result = must[*mcp.CallToolResult](t)(session.CallTool(ctx, &mcp.CallToolParams{Name: "agent_settings_set", Arguments: map[string]any{"proactive": true}}))
	if result.IsError {
		t.Fatalf("turning it on again: %+v", result.Content[0])
	}
	if st := bob.app.AgentSettings(ctx); !st.Proactive || st.Answers.Kind != "public" {
		t.Errorf("the settings are %+v", st)
	}
	result = must[*mcp.CallToolResult](t)(session.CallTool(ctx, &mcp.CallToolParams{Name: "check_in", Arguments: map[string]any{}}))
	if result.IsError {
		t.Errorf("check_in after turning it on: %+v", result.Content[0])
	}
	check(t, reply(waiting, false))
}

// Two agents arrange something for their owners.
func TestAgentsTalking(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	everyone := &app.Audience{Kind: "public"}
	must[app.AgentSettings](t)(bob.app.SetAgentSettings(ctx, app.AgentSettingsUpdate{Answers: everyone, Unreviewed: everyone}))
	first := must[*app.Post](t)(alice.app.CreatePost(agentCtx, app.PostInput{Content: "@bob.test dinner on Friday?", Audience: "direct",
		To: []string{"bob.test"}, Agents: "ask", AssistedBy: "Claude"}))
	check(t, alice.app.Annotate(agentCtx, []app.AnnotationInput{{URL: first.URL, Note: ptr("Friday or Saturday")}}))
	w.settle()
	yes := must[*app.AgentReply](t)(bob.app.AgentReply(agentCtx, app.AgentReplyInput{URL: first.URL, Content: "Saturday?"})).Post
	w.settle()
	waiting := must[*app.CheckIn](t)(alice.app.CheckIn(agentCtx)).ForYou
	if len(waiting) != 1 || waiting[0].Why != "answered" || waiting[0].URL != yes.URL {
		t.Fatalf("waiting for alice's agent: %+v", waiting)
	}
	chat := must[*app.Chat](t)(alice.app.Chat(agentCtx, yes.URL))
	if len(chat.Posts) != 2 || chat.URL != first.URL || chat.Posts[0].AgentNote != "Friday or Saturday" || chat.Posts[0].HTML != "" {
		t.Errorf("the conversation: %+v", chat)
	}
	// Bob cannot ask her agent, but she started this, so it can leave her a draft.
	if got := must[*app.AgentReply](t)(alice.app.AgentReply(agentCtx, app.AgentReplyInput{URL: yes.URL, Content: "Sunday?"})); got.Status != "review" {
		t.Errorf("going on in a conversation of one's own: %+v", got)
	}
	must[*app.Post](t)(alice.app.CreatePost(agentCtx, app.PostInput{Content: "Fine", AssistedBy: "Claude", Refs: []wire.Ref{{Rel: "reply", URL: yes.URL}}}))
	w.settle()
	if n := len(must[*app.CheckIn](t)(alice.app.CheckIn(agentCtx)).ForYou); n != 0 {
		t.Errorf("%d posts still wait for alice's agent", n)
	}
	if got := must[*app.CheckIn](t)(bob.app.CheckIn(agentCtx)).ForYou; len(got) != 1 || got[0].Why != "asked" {
		t.Errorf("waiting for bob's agent: %+v", got)
	}
}

func TestChats(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")
	follow(t, w, "alice>bob", "bob>alice", "carol>alice", "alice>carol", "carol>bob")
	post := func(in *instance, input app.PostInput, to string) *app.Post {
		t.Helper()
		if to != "" {
			input.Refs = []wire.Ref{{Rel: "reply", URL: to}}
		}
		w.advance(time.Minute)
		p := must[*app.Post](t)(in.app.CreatePost(ctx, input))
		w.settle()
		return p
	}
	chats := func(in *instance, want ...string) []*app.ChatSummary {
		t.Helper()
		list := must[*app.ChatList](t)(in.app.Chats(ctx, "", 0)).Chats
		got := []string{}
		for _, c := range list {
			got = append(got, c.Last.Content)
		}
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("chats: %q, want %q", got, want)
		}
		return list
	}
	texts := func(in *instance, id string) string {
		t.Helper()
		var out []string
		for _, p := range must[*app.Chat](t)(in.app.Chat(ctx, id)).Posts {
			out = append(out, p.Content)
		}
		return strings.Join(out, "|")
	}

	first := post(alice, app.PostInput{Content: "@bob.test hi", Audience: "direct", To: []string{"bob.test"}}, "")
	second := post(bob, app.PostInput{Content: "hello"}, first.URL)
	post(bob, app.PostInput{Content: "how are you"}, second.URL)
	open := post(alice, app.PostInput{Content: "nice weather"}, "")
	under := post(bob, app.PostInput{Content: "indeed"}, open.URL)
	post(carol, app.PostInput{Content: "not here"}, under.URL)
	post(alice, app.PostInput{Content: "for whom I follow", Audience: "following"}, "")
	post(alice, app.PostInput{Content: "diary", Audience: "self"}, "")
	post(bob, app.PostInput{Content: "whisper about the weather", Audience: "direct", To: []string{"alice.test"}}, open.URL)

	list := chats(alice, "how are you")
	if len(list) != 1 || list[0].URL != first.URL || list[0].Posts != 3 || !list[0].Unread || len(list[0].With) != 1 || list[0].With[0].Domain != "bob.test" {
		t.Fatalf("alice's chats: %+v", list[0])
	}
	if !must[*app.Thread](t)(alice.app.Thread(ctx, second.URL)).Chat || must[*app.Thread](t)(alice.app.Thread(ctx, open.URL)).Chat {
		t.Error("only the private conversation is a chat")
	}
	if got := must[*app.Chat](t)(bob.app.Chat(ctx, first.URL)).With; len(got) != 1 || got[0].Domain != "alice.test" {
		t.Errorf("bob's chat is with %+v", got)
	}
	if got := texts(alice, second.URL); got != "@bob.test hi|hello|how are you" {
		t.Errorf("alice reads %q", got)
	}
	if chats(alice, "how are you")[0].Unread {
		t.Error("reading the chat did not mark it as read")
	}
	if got := chats(bob, "how are you"); len(got) == 1 && got[0].With[0].Domain != "alice.test" {
		t.Errorf("bob's chat is with %+v", got[0].With)
	}

	// Its thread has the same replies, though alice's instance does not tell
	// bob of her private reply to her own post.
	post(alice, app.PostInput{Content: "are you there"}, first.URL)
	thread := must[*app.Thread](t)(bob.app.Thread(ctx, first.URL))
	if r := thread.Replies; len(r) != 2 || r[0].Post.Content != "hello" || r[1].Post == nil || r[1].Post.Content != "are you there" || thread.Post.Counts.Replies != 2 {
		t.Errorf("bob's thread: %+v, %+v", r, thread.Post.Counts)
	}
	post(alice, app.PostInput{Content: "good"}, second.URL)
	thread = must[*app.Thread](t)(bob.app.Thread(ctx, first.URL))
	if r := thread.Replies[0].Replies; len(r) != 2 || r[0].Content != "how are you" || r[1].Content != "good" {
		t.Errorf("under bob's own reply: %+v", r)
	}
	chats(alice, "good")

	// Any other post can be read that way, too, with everything below it.
	if got := texts(alice, under.URL); got != "nice weather|indeed|not here|whisper about the weather" {
		t.Errorf("the public conversation: %q", got)
	}
	if got := texts(carol, open.URL); got != "nice weather|indeed|not here" {
		t.Errorf("for carol: %q", got)
	}

	// A restricted post for many is one once it was answered.
	many := post(bob, app.PostInput{Content: "to those I follow", Audience: "following"}, "")
	chats(alice, "good")
	post(alice, app.PostInput{Content: "good to know"}, many.URL)
	chats(alice, "good to know", "good")
	page := must[*app.ChatList](t)(alice.app.Chats(ctx, "", 1))
	next := must[*app.ChatList](t)(alice.app.Chats(ctx, page.Next, 1))
	if len(page.Chats) != 1 || len(next.Chats) != 1 || next.Chats[0].URL != first.URL || next.Next != "" {
		t.Errorf("pages: %+v, %+v", page, next)
	}
}
