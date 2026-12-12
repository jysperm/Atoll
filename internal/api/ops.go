package api

import (
	"bytes"
	"context"
	"encoding/base64"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/wire"
)

// mcpContext prepares a context for an operation called by an agent: agents
// read Markdown, so rendered HTML is left out of what they get back.
func mcpContext(ctx context.Context) context.Context { return app.MarkdownOnly(ctx) }

type none struct{}

func New(a *app.App) *Registry {
	r := &Registry{}

	// --- Profile ---

	add(r, "profile_get", "Get the owner's public profile: domain, name, summary and avatar.",
		func(ctx context.Context, _ none) (app.Profile, error) {
			return a.Profile(ctx), nil
		}, readOnly())

	add(r, "profile_update", "Change the owner's name, summary or avatar. Fields left out are unchanged.",
		func(ctx context.Context, in app.ProfileUpdate) (app.Profile, error) {
			return a.UpdateProfile(ctx, in)
		})

	// --- The owner's content ---

	add(r, "post_create", `Publish new content as the owner. Everything the owner publishes is a post: a short note, a long article, a photo, a reply to or comment on something, a change in their life.

To reply to or comment on something, add a ref with rel "reply" and its URL (an Atoll item id or any web page). A reply with no audience of its own goes to the same circle as what it replies to: the same group, or only the author when the original was restricted.

To import history from elsewhere, set published_at to when it was originally written.`,
		func(ctx context.Context, in app.PostInput) (*app.Post, error) {
			return a.CreatePost(ctx, in)
		})

	add(r, "post_update", "Edit one of the owner's own posts. Fields left out are unchanged. People who already have the post receive the new version.",
		func(ctx context.Context, in app.PostUpdate) (*app.Post, error) {
			return a.UpdatePost(ctx, in)
		})

	type postID struct {
		ID string `json:"id" jsonschema:"the post's id (a URL)"`
	}
	add(r, "post_delete", "Delete one of the owner's own posts. The content is erased and people who had it are told it is gone. Copies others already hold cannot be recalled.",
		func(ctx context.Context, in postID) (OK, error) {
			return ok, a.DeletePost(ctx, in.ID)
		}, destructive())

	add(r, "post_get", "Get one post, the owner's or anyone else's, with the conversation around it: what it replies to and the replies to it.",
		func(ctx context.Context, in postID) (*app.Thread, error) {
			return a.Thread(ctx, in.ID)
		}, readOnly())

	type listInput struct {
		Before string `json:"before,omitempty" jsonschema:"the 'next' value of the previous page"`
		Limit  int    `json:"limit,omitempty" jsonschema:"page size, 30 by default, at most 100"`
	}
	add(r, "post_list", "List the owner's own posts, newest first.",
		func(ctx context.Context, in listInput) (*app.PostList, error) {
			return a.OwnPosts(ctx, in.Before, in.Limit, false)
		}, readOnly())

	type reactInput struct {
		Rel string `json:"rel" jsonschema:"like or repost"`
		URL string `json:"url" jsonschema:"id of the post, or any web page"`
		On  *bool  `json:"on,omitempty" jsonschema:"true (default) to like or repost, false to take it back"`
	}
	add(r, "react", "Like or repost something as the owner, or take a like or repost back. The author is told.",
		func(ctx context.Context, in reactInput) (OK, error) {
			return ok, a.React(ctx, in.Rel, in.URL, in.On == nil || *in.On)
		})

	type mediaInput struct {
		URL  string `json:"url,omitempty" jsonschema:"web address to fetch the file from"`
		Data string `json:"data,omitempty" jsonschema:"the file itself, base64-encoded, when it is not on the web"`
		Alt  string `json:"alt,omitempty" jsonschema:"a description of the image for people who cannot see it"`
	}
	add(r, "media_import", "Store an image, video or audio file on the owner's instance so it can be attached to a post or used as an avatar. Give either a URL to fetch or the data itself. Returns the id to pass as 'media'.",
		func(ctx context.Context, in mediaInput) (*app.Media, error) {
			if in.Data != "" {
				raw, err := base64.StdEncoding.DecodeString(in.Data)
				if err != nil {
					return nil, &app.Error{Status: 400, Message: "data must be base64"}
				}
				return a.SaveMedia(ctx, bytes.NewReader(raw), in.Alt)
			}
			if in.URL == "" {
				return nil, &app.Error{Status: 400, Message: "give a url or data"}
			}
			return a.ImportMedia(ctx, in.URL, in.Alt)
		})

	// --- Reading ---

	add(r, "timeline_get", `Read the owner's timeline: their own posts and everything from the people they follow and the groups they are in, newest first.

Each entry is either a single post, or a card in which an agent gathered posts under a heading. Posts may carry an annotation an agent left (highlight, fold, tags, a reason).`,
		func(ctx context.Context, in app.TimelineQuery) (*app.Timeline, error) {
			return a.Timeline(ctx, in)
		}, readOnly())

	add(r, "timeline_refresh", "Pull every followed feed and group now, instead of waiting for the next scheduled pull. Call this before reading the timeline when it should be up to the minute.",
		func(ctx context.Context, _ none) (OK, error) {
			return ok, a.Refresh(ctx)
		})

	// --- People ---

	type domainInput struct {
		Domain string `json:"domain" jsonschema:"the person's domain, such as alice.example"`
	}
	add(r, "person_lookup", "Find out who is behind a domain: whether it runs Atoll, their name and summary, and how they relate to the owner.",
		func(ctx context.Context, in domainInput) (*app.Connection, error) {
			return a.LookupPerson(ctx, in.Domain)
		}, readOnly())

	type personPostsInput struct {
		Domain string `json:"domain"`
		Before string `json:"before,omitempty"`
		Limit  int    `json:"limit,omitempty"`
	}
	add(r, "person_posts", "List what one person has published, as far as the owner may see it, newest first.",
		func(ctx context.Context, in personPostsInput) (*app.PostList, error) {
			return a.PersonPosts(ctx, in.Domain, in.Before, in.Limit)
		}, readOnly())

	type followInput struct {
		Domain string `json:"domain"`
		Silent bool   `json:"silent,omitempty" jsonschema:"follow without telling them"`
	}
	add(r, "follow", "Follow a person: their posts start appearing on the owner's timeline. They are told, unless silent is set.",
		func(ctx context.Context, in followInput) (*app.Connection, error) {
			return a.Follow(ctx, in.Domain, in.Silent)
		})

	add(r, "unfollow", "Stop following a person.",
		func(ctx context.Context, in domainInput) (OK, error) {
			return ok, a.Unfollow(ctx, in.Domain)
		})

	type people struct {
		People []app.Connection `json:"people"`
	}
	add(r, "following_list", "List the people the owner follows.",
		func(ctx context.Context, _ none) (people, error) {
			list, err := a.Following(ctx)
			return people{People: list}, err
		}, readOnly())

	add(r, "followers_list", "List the people who have announced that they follow the owner. People who follow silently are not known.",
		func(ctx context.Context, _ none) (people, error) {
			list, err := a.Followers(ctx)
			return people{People: list}, err
		}, readOnly())

	// --- Groups ---

	type groups struct {
		Groups []*app.Group `json:"groups"`
	}
	add(r, "group_list", "List the groups the owner runs, is a member of, has asked to join or has been invited to.",
		func(ctx context.Context, _ none) (groups, error) {
			list, err := a.Groups(ctx)
			return groups{Groups: list}, err
		}, readOnly())

	type groupURL struct {
		URL string `json:"url" jsonschema:"the group's URL"`
	}
	add(r, "group_get", "Get a group's details and members. Works for any group URL, including one the owner has no relation to yet.",
		func(ctx context.Context, in groupURL) (*app.Group, error) {
			return a.GroupDetail(ctx, in.URL)
		}, readOnly())

	type groupPostsInput struct {
		URL    string `json:"url"`
		Before string `json:"before,omitempty"`
		Limit  int    `json:"limit,omitempty"`
	}
	add(r, "group_posts", "List what has been posted in a group the owner is in, newest first.",
		func(ctx context.Context, in groupPostsInput) (*app.PostList, error) {
			return a.GroupPosts(ctx, in.URL, in.Before, in.Limit)
		}, readOnly())

	add(r, "group_create", "Create a group run by the owner. Members publish group content on their own instances; the owner decides who is a member.",
		func(ctx context.Context, in app.GroupInput) (*app.Group, error) {
			return a.CreateGroup(ctx, in)
		})

	add(r, "group_update", "Change a group the owner runs. Fields left out are unchanged.",
		func(ctx context.Context, in app.GroupUpdate) (*app.Group, error) {
			return a.UpdateGroup(ctx, in)
		})

	add(r, "group_delete", "Delete a group the owner runs. Members lose access to each other's group content.",
		func(ctx context.Context, in groupURL) (OK, error) {
			return ok, a.DeleteGroup(ctx, in.URL)
		}, destructive())

	type groupMember struct {
		URL    string `json:"url" jsonschema:"URL of a group the owner runs"`
		Domain string `json:"domain"`
	}
	add(r, "group_invite", "Invite a person to a group the owner runs. They become a member once they accept.",
		func(ctx context.Context, in groupMember) (OK, error) {
			return ok, a.InviteToGroup(ctx, in.URL, in.Domain)
		})

	type groupMemberAction struct {
		URL    string `json:"url" jsonschema:"URL of a group the owner runs"`
		Domain string `json:"domain"`
		Action string `json:"action" jsonschema:"approve or reject a request to join, or remove a member or a pending invitation"`
	}
	add(r, "group_member_set", "Approve or reject someone's request to join a group the owner runs, or remove a member.",
		func(ctx context.Context, in groupMemberAction) (OK, error) {
			return ok, a.SetMember(ctx, in.URL, in.Domain, in.Action)
		})

	add(r, "group_join", "Accept an invitation to a group, or ask to join a group that takes requests. Membership starts once the group's owner has it on their list.",
		func(ctx context.Context, in groupURL) (*app.Group, error) {
			return a.JoinGroup(ctx, in.URL)
		})

	add(r, "group_leave", "Leave a group, decline an invitation, or withdraw a request to join.",
		func(ctx context.Context, in groupURL) (OK, error) {
			return ok, a.LeaveGroup(ctx, in.URL)
		})

	// --- Notifications ---

	type notificationsInput struct {
		Before int64 `json:"before,omitempty" jsonschema:"the 'next' value of the previous page"`
		Limit  int   `json:"limit,omitempty"`
	}
	add(r, "notifications_list", "List what others have done that concerns the owner: replies, likes, mentions, new followers, group invitations and requests.",
		func(ctx context.Context, in notificationsInput) (*app.NotificationList, error) {
			return a.Notifications(ctx, in.Before, in.Limit)
		}, readOnly())

	add(r, "notifications_read", "Mark every notification as read.",
		func(ctx context.Context, _ none) (OK, error) {
			return ok, a.MarkNotificationsRead(ctx)
		})

	type moderateInput struct {
		MentionID int64  `json:"mention_id" jsonschema:"the mention_id of a reply, from post_get on one of the owner's posts"`
		Action    string `json:"action" jsonschema:"approve (a mention from outside Atoll that is pending), hide, or show (what was hidden)"`
	}
	add(r, "mention_moderate", "Decide whether a reply or mention is listed under one of the owner's posts. Hiding it does not delete it from its author's instance.",
		func(ctx context.Context, in moderateInput) (OK, error) {
			return ok, a.ModerateMention(ctx, in.MentionID, in.Action)
		})

	// --- Curation ---

	add(r, "curation_get", "Get what an agent needs before curating the owner's timeline: the owner's standing instructions, the feedback they gave on individual posts, and how much of the timeline has not been looked at yet.",
		func(ctx context.Context, _ none) (*app.CurationState, error) {
			return a.CurationState(ctx)
		}, readOnly())

	type annotateInput struct {
		Items []app.AnnotationInput `json:"items"`
	}
	add(r, "curation_annotate", `Mark individual timeline posts for the owner: highlight what matters to them, fold what does not, add topic tags, and say why in a few words.

Fold instead of hiding: the owner can always expand a folded post. Leave ordinary posts alone; most of a timeline needs no annotation.`,
		func(ctx context.Context, in annotateInput) (OK, error) {
			return ok, a.Annotate(ctx, in.Items)
		})

	add(r, "curation_card_save", `Gather timeline posts into one card under a heading, or replace an existing card. The first post is shown; the others fold away under it.

Use a card when posts truly belong together: one person posting many times about the same thing, several people posting the same news, or friends posting about one event. A card can also hold a single post that is too involved to take in at a glance, with a short summary of it. Write a summary only when it tells the owner something the posts do not show at a glance; the owner prefers reading people's own words, and most cards need only a title.`,
		func(ctx context.Context, in app.CardInput) (*app.Card, error) {
			return a.SaveCard(ctx, in)
		})

	type cardID struct {
		ID string `json:"id"`
	}
	add(r, "curation_card_delete", "Remove a card. Its posts go back to appearing on their own.",
		func(ctx context.Context, in cardID) (OK, error) {
			return ok, a.DeleteCard(ctx, in.ID)
		}, destructive())

	type cards struct {
		Cards []*app.Card `json:"cards"`
	}
	add(r, "curation_card_list", "List the cards on the timeline, newest first.",
		func(ctx context.Context, _ none) (cards, error) {
			list, err := a.Cards(ctx)
			return cards{Cards: list}, err
		}, readOnly())

	add(r, "curation_clear", "Remove every card and annotation, returning the timeline to plain chronological order.",
		func(ctx context.Context, _ none) (OK, error) {
			return ok, a.ClearCuration(ctx)
		}, destructive())

	type instructionsInput struct {
		Instructions string `json:"instructions" jsonschema:"the full new text, replacing the old"`
	}
	add(r, "curation_instructions_set", "Replace the owner's standing instructions for their timeline. Do this when the owner states a lasting preference, or to fold their accumulated feedback into the instructions; keep what they wrote and say it in their words.",
		func(ctx context.Context, in instructionsInput) (OK, error) {
			return ok, a.SetInstructions(ctx, in.Instructions)
		})

	type feedbackInput struct {
		ID   string `json:"id" jsonschema:"id of the post the owner reacted to"`
		Kind string `json:"kind" jsonschema:"more or less"`
		Note string `json:"note,omitempty"`
	}
	add(r, "curation_feedback_add", "Record that the owner wants to see more or less of posts like a given one.",
		func(ctx context.Context, in feedbackInput) (OK, error) {
			return ok, a.AddFeedback(ctx, in.ID, in.Kind, in.Note)
		})

	type feedbackIDs struct {
		IDs []int64 `json:"ids"`
	}
	add(r, "curation_feedback_resolve", "Remove feedback entries once they have been taken into account, usually after folding them into the instructions.",
		func(ctx context.Context, in feedbackIDs) (OK, error) {
			return ok, a.ResolveFeedback(ctx, in.IDs)
		})

	type reviewedInput struct {
		Until string `json:"until,omitempty" jsonschema:"RFC 3339 time up to which the timeline has been looked at; now when left out"`
	}
	add(r, "curation_mark_reviewed", "Record how far the timeline has been curated, so the next run can start from there.",
		func(ctx context.Context, in reviewedInput) (OK, error) {
			return ok, a.MarkReviewed(ctx, in.Until)
		})

	// --- For the site's visitors ---

	type publicProfile struct {
		Profile   app.Profile `json:"profile"`
		Following int         `json:"following"`
		Followers int         `json:"followers"`
		FeedURL   string      `json:"feed_url"`
	}
	add(r, "public_profile", "",
		func(ctx context.Context, _ none) (publicProfile, error) {
			out := publicProfile{Profile: a.Profile(ctx), FeedURL: a.BaseURL() + wire.PathFeed}
			a.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM follows`).Scan(&out.Following)
			a.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM followers WHERE active = 1`).Scan(&out.Followers)
			return out, nil
		}, public())

	add(r, "public_timeline", "",
		func(ctx context.Context, in listInput) (*app.PostList, error) {
			return a.PublicTimeline(ctx, in.Before, in.Limit)
		}, public())

	add(r, "public_thread", "",
		func(ctx context.Context, in postID) (*app.Thread, error) {
			return a.PublicThread(ctx, in.ID)
		}, public())

	type publicGroupInput struct {
		Slug   string `json:"slug"`
		Before string `json:"before,omitempty"`
	}
	add(r, "public_group", "",
		func(ctx context.Context, in publicGroupInput) (*app.PublicGroup, error) {
			return a.PublicGroup(ctx, in.Slug, in.Before)
		}, public())

	return r
}
