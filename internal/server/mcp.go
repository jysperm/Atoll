package server

import (
	"context"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// instructions is what every connected agent is told about Atoll. It carries
// the product's stance on curation, which the tools alone cannot express.
const instructions = `Atoll is a decentralized social network. This server is one person's instance, at their own domain; you are acting as that person, the owner.

How it works
- People are identified by domain, like alice.example. Everyone publishes on their own instance and others pull it. Following someone means pulling their feed; it is public and they are told, unless it is done silently.
- Everything a person publishes is a post: notes, articles, photos, replies. A post is identified by its URL.
- A reply is a new post on the replier's own instance that refers to the original. A quote is a standalone post on the owner's timeline that shows the quoted Atoll post or web page as a card; ordinary links in text stay plain links. The owner's posts carry counts and, through post_get, the replies and quotes to them.
- Anyone can react to someone else's post with one emoji. Only its author learns who did, unless the person makes the reaction public; then it also brings the post to their followers.
- Posts are public, or restricted to the people the owner follows, to named people, or to a group's members.
- A group belongs to one person, who decides who is a member. Members post in it from their own instances.

Working with the owner
- Write as the owner would, and publish only what they asked for. Publishing, reacting publicly, following, joining and deleting are visible to other people; when a request is ambiguous about those, ask first.
- Content is Markdown. Mention someone by writing @their.domain.
- Mark what you publish with assisted_by and the name of your model, such as "Claude Opus 5.5", unless the owner says otherwise. Readers see it beside the post. Leave it off history you import for the owner.
- Deleted posts cannot be recalled from instances that already received them.
- When discovery is on, discover finds public posts on a topic from anyone, not only people the owner follows. Use it when they want to explore something.

Curating the timeline
The owner reads the timeline on their own site. You can shape what they see there with the curation tools, which work after the fact: nothing is hidden or rewritten, and the owner can always switch to plain chronological order.
- Start with curation_get for the owner's standing instructions and their recent feedback, then read the timeline with timeline_get (view "chronological", since the reviewed_until time).
- Highlight sparingly. Fold what the instructions say the owner does not care for. Leave everything else untouched: an ordinary post needs no annotation, no tags and no reason.
- Gather posts into a stack only when they belong together: one person posting many times about one thing, the same news from several people, or several friends posting about one event.
- Do not summarize ordinary posts. The owner wants to read people's own words. Write a summary only when duplicates are truly excessive, or to state what posts from several sources have in common; keep it short.
- The latest replies from people the owner follows appear under a post by themselves. Choose others, or none, with curation_annotate only when that clearly serves the owner better.
- Beside the timeline, Currents shows what people are talking about: 1 or 2 topics set with curation_topics_set. Update them when discussions have moved on, and leave them when they have not.
- When you are done, call curation_mark_reviewed. When the owner tells you a lasting preference, save it with curation_instructions_set.`

func (s *Server) newMCPHandler() http.Handler {
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "atoll",
		Title:   "Atoll (" + s.cfg.Domain + ")",
		Version: s.app.Version(),
		Icons:   []mcp.Icon{{Source: s.cfg.BaseURL() + "/assets/icon-512.png", MIMEType: "image/png", Sizes: []string{"512x512"}}},
	}, &mcp.ServerOptions{Instructions: instructions})
	s.ops.RegisterTools(server)
	addPrompts(server)

	// Stateless: every request stands alone, so the instance keeps no MCP
	// sessions and a restart is invisible to clients.
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{
			Stateless:    true,
			JSONResponse: true,
			// The endpoint is always behind a bearer token, which is what DNS
			// rebinding protection would otherwise stand in for; and behind a
			// reverse proxy on the same machine that protection rejects every request.
			DisableLocalhostProtection: true,
		})

	// A token is either copied by the owner from the settings page, or
	// obtained through OAuth (oauth.go), which the 401 points clients to.
	verify := func(ctx context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
		if s.agentOf(ctx, token) == "" {
			return nil, auth.ErrInvalidToken
		}
		return &auth.TokenInfo{UserID: s.cfg.Domain}, nil
	}
	protected := auth.RequireBearerToken(verify, &auth.RequireBearerTokenOptions{
		ResourceMetadataURL: s.resourceMetadataURL(),
		// agentOf checks expiry itself, and copied tokens never expire.
		AllowMissingExpiration: true,
	})(handler)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			s.handleCORSPreflight(w, r)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Expose-Headers", "WWW-Authenticate")
		protected.ServeHTTP(w, r)
	})
}

func (s *Server) handleCORSPreflight(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	h.Set("Access-Control-Allow-Headers", "Content-Type, Authorization, MCP-Protocol-Version")
	h.Set("Access-Control-Max-Age", "86400")
	w.WriteHeader(http.StatusNoContent)
}

func addPrompts(server *mcp.Server) {
	prompt := func(name, title, description, text string) {
		server.AddPrompt(&mcp.Prompt{Name: name, Title: title, Description: description},
			func(context.Context, *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
				return &mcp.GetPromptResult{
					Description: description,
					Messages:    []*mcp.PromptMessage{{Role: "user", Content: &mcp.TextContent{Text: text}}},
				}, nil
			})
	}

	prompt("curate_timeline", "Curate my timeline", "Go through what is new on the timeline and shape how it is shown.",
		`Curate my Atoll timeline.

1. Call curation_get. Read my instructions and my feedback.
2. Call timeline_refresh, then read what is new with timeline_get (view "chronological", since reviewed_until; page through all of it).
3. Following my instructions: highlight the few posts I would not want to miss, fold the ones I have said I do not care for, and gather posts that are about the same thing into stacks. Leave ordinary posts alone.
4. Do not write summaries of ordinary posts. Summarize only where many posts repeat the same thing or where it helps to say what several sources have in common.
5. If my feedback shows a lasting preference, fold it into my instructions with curation_instructions_set and resolve those feedback entries.
6. If people are discussing something new, update the 1 or 2 topics with curation_topics_set.
7. Call curation_mark_reviewed, then tell me briefly what you did.`)

	prompt("catch_up", "Catch me up", "Tell me what happened since I last looked.",
		`Catch me up on Atoll.

Call timeline_refresh, then read my notifications (notifications_list) and what is new on my timeline (timeline_get). Tell me, briefly and in this order: who replied to me, quoted me or mentioned me and what they said; group invitations or requests waiting for me; then what the people I follow have been posting, grouped by topic, naming who said what. Quote people instead of paraphrasing when it is short. Do not publish or change anything.`)

	prompt("import_history", "Import my history", "Bring my posts from another platform, or my own notes, into Atoll.",
		`Help me import my earlier writing into Atoll.

Ask me where it is (an export file, a folder of notes, another platform) and which parts I want public. Show me a small sample of how the posts will look before importing the rest. For each one, call post_create with published_at set to when it was originally written, keeping my wording. Bring images over with media_import. Long pieces become type "article" with a title; short ones stay notes. Tell me the count when you are done.`)
}
