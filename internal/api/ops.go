package api

import (
	"bytes"
	"context"
	"encoding/base64"

	"github.com/jysperm/Atoll/internal/app"
)

// mcpContext prepares a context for an operation called by an agent: agents
// read Markdown, so rendered HTML is left out of what they get back.
func mcpContext(ctx context.Context) context.Context { return app.ByAgent(app.MarkdownOnly(ctx)) }

type none struct{}

func New(a *app.App) *Registry {
	r := &Registry{}

	// --- Profile ---

	add(r, "profile_get", "Get the owner's public profile: domain, name, summary and avatar.",
		func(ctx context.Context, _ none) (app.Profile, error) {
			return a.Profile(ctx), nil
		}, readOnly())

	add(r, "profile_update", "Change the owner's name, summary or avatar, whether everyone can see whom they follow, or say that they moved to or from another domain. Fields left out are unchanged.",
		func(ctx context.Context, in app.ProfileUpdate) (app.Profile, error) {
			return a.UpdateProfile(ctx, in)
		})

	type details struct {
		Details []app.Detail `json:"details"`
	}
	add(r, "profile_details_get", "Get the owner's profile details, such as where they live or work, with who may see each.",
		func(ctx context.Context, _ none) (details, error) {
			return details{Details: a.OwnDetails(ctx)}, nil
		}, readOnly())

	add(r, "profile_details_set", "Replace the owner's profile details with this list, in the order to show them. A field can be given more than once. Nothing is published and nobody is told; to tell people of a change, write a post.",
		func(ctx context.Context, in details) (details, error) {
			list, err := a.SetDetails(ctx, in.Details)
			return details{Details: list}, err
		})

	// --- The owner's content ---

	add(r, "post_create", `Publish new content as the owner. Everything the owner publishes is a post: a short note, a long article, a photo, a reply to or comment on something.

To reply to or comment on something, add a ref with rel "reply" and its URL (an Atoll post or any web page). A reply with no audience of its own goes to the same circle as what it replies to: the same group, or only the author when the original was restricted. In a group, only members can reply. To quote a post or share a web page as a card on the owner's timeline instead, use rel "quote" (ordinary links in content stay plain links; the first quote is shown as a full card).

To import history from elsewhere, set published_at to when it was originally written.`,
		func(ctx context.Context, in app.PostInput) (*app.Post, error) {
			return a.CreatePost(ctx, in)
		})

	add(r, "post_update", "Edit one of the owner's own posts. Fields left out are unchanged. People who already have the post receive the new version.",
		func(ctx context.Context, in app.PostUpdate) (*app.Post, error) {
			return a.UpdatePost(ctx, in)
		})

	type quoteURL struct {
		URL string `json:"url" jsonschema:"the post or web page URL to quote"`
	}
	add(r, "quote_preview", "Resolve a URL the owner is about to quote: the Atoll post if it is one, otherwise its page's preview card, or just the URL.",
		func(ctx context.Context, in quoteURL) (*app.Quote, error) {
			return a.PreviewQuote(ctx, in.URL)
		}, readOnly())

	type postURL struct {
		URL string `json:"url" jsonschema:"the post's URL"`
	}
	add(r, "post_delete", "Delete one of the owner's own posts. Nobody can get it any more, and people who had it are told it is gone. Copies others already hold cannot be recalled.",
		func(ctx context.Context, in postURL) (OK, error) {
			return ok, a.DeletePost(ctx, in.URL)
		}, destructive())

	add(r, "post_get", "Get one post, the owner's or anyone else's, with the conversation around it: what it replies to and the replies to it.",
		func(ctx context.Context, in postURL) (*app.Thread, error) {
			return a.Thread(ctx, in.URL)
		}, readOnly())

	type listInput struct {
		Before string `json:"before,omitempty" jsonschema:"the 'next' value of the previous page"`
		Limit  int    `json:"limit,omitempty" jsonschema:"page size, 30 by default, at most 100"`
	}
	type ownListInput struct {
		Only string `json:"only,omitempty" jsonschema:"posts (outside groups, leaving out replies), groups (everything posted in groups) or replies (outside groups); all of them when left out"`
		listInput
	}
	add(r, "post_list", "List the owner's own posts, newest first.",
		func(ctx context.Context, in ownListInput) (*app.PostList, error) {
			return a.OwnPosts(ctx, in.Only, in.Before, in.Limit)
		}, readOnly())

	type reaction struct {
		Reaction *app.OwnReaction `json:"reaction,omitempty"`
	}
	add(r, "react", "React to a post with an emoji as the owner, change that reaction, or take it back. The owner has one reaction per post and cannot react to their own. The author sees who reacted; nobody else does unless the reaction is made public.",
		func(ctx context.Context, in app.ReactInput) (reaction, error) {
			own, err := a.React(ctx, in)
			return reaction{Reaction: own}, err
		})

	type reactors struct {
		Reactors []app.Reactor `json:"reactors"`
	}
	add(r, "reactions_list", "List who reacted to a post and with what. On the owner's own posts this includes the reactions only the owner can see.",
		func(ctx context.Context, in postURL) (reactors, error) {
			list, err := a.Reactors(ctx, in.URL)
			return reactors{Reactors: list}, err
		}, readOnly())

	type mediaInput struct {
		URL  string `json:"url,omitempty" jsonschema:"web address to fetch the file from"`
		Data string `json:"data,omitempty" jsonschema:"the file itself, base64-encoded, when it is not on the web"`
		Alt  string `json:"alt,omitempty" jsonschema:"a description of the image, for people who cannot see it and for discovery"`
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

Each entry is either a single post, or a stack in which an agent gathered posts under a heading. Posts may carry what an agent added before (highlight, fold, a reason, a translation, a note).`,
		func(ctx context.Context, in app.TimelineQuery) (*app.Timeline, error) {
			return a.Timeline(ctx, in)
		}, readOnly())

	add(r, "conversation_get", "Get the whole conversation that a post belongs to, from its first post on, in the order it was written, and which of your answers in it the owner changed or discarded.",
		func(ctx context.Context, in postURL) (*app.Chat, error) {
			return a.Chat(ctx, in.URL)
		}, readOnly())

	add(r, "conversation_list", "List the owner's private conversations, the last active first.",
		func(ctx context.Context, in listInput) (*app.ChatList, error) {
			return a.Chats(ctx, in.Before, in.Limit)
		}, readOnly())

	add(r, "search", "Find posts by the words in them, newest first: everything this instance has, from people the owner follows, groups and conversations, including the owner's private posts.",
		func(ctx context.Context, in app.SearchQuery) (*app.PostList, error) {
			return a.Search(ctx, in)
		}, readOnly())

	add(r, "timeline_refresh", "Pull every followed feed and group now, instead of waiting for the next scheduled pull. Call this before reading the timeline when it has to be current.",
		func(ctx context.Context, _ none) (OK, error) {
			return ok, a.Refresh(ctx)
		})

	// --- Discovery ---

	add(r, "discover", `Find public posts about something, from anyone in the network and not only people the owner follows. Posts are matched by meaning, in any language, whatever words they use.

To follow a topic, ask again from time to time with since. To look around without a topic, ask with random instead of a query. Discovery has to be turned on; discovery_get tells.`,
		func(ctx context.Context, in app.DiscoverQuery) (*app.Discovered, error) {
			return a.Discover(ctx, in)
		}, readOnly())

	add(r, "discovery_get", "Get whether the owner's instance takes part in discovery, and what it holds of the shared index.",
		func(ctx context.Context, _ none) (*app.DiscoveryState, error) {
			return a.Discovery(ctx)
		}, readOnly())

	type discoverySetInput struct {
		Enabled bool `json:"enabled"`
	}
	add(r, "discovery_set", "Turn discovery on or off. While it is on, all of the owner's public posts can be found by anyone, and the owner's instance keeps part of the index for others. Turning it on for the first time downloads a model of about 240 MB.",
		func(ctx context.Context, in discoverySetInput) (*app.DiscoveryState, error) {
			return a.SetDiscovery(ctx, in.Enabled)
		})

	// --- People ---

	type domainInput struct {
		Domain string `json:"domain" jsonschema:"the person's domain, such as alice.example"`
	}
	add(r, "person_lookup", "Find out who is behind a domain: whether it runs Atoll, their name and summary, and how they relate to the owner. A domain can redirect, so the answer may be about another one: use the domain in it from there on.",
		func(ctx context.Context, in domainInput) (*app.Connection, error) {
			return a.LookupPerson(ctx, in.Domain)
		}, readOnly())

	add(r, "person_details", "Get a person's profile details, such as where they live or work, as far as the owner may see them, and whether their agent answers the owner. A link is verified when its page links back to the person's domain.",
		func(ctx context.Context, in domainInput) (*app.PersonProfile, error) {
			return a.PersonProfile(ctx, in.Domain)
		}, readOnly())

	type personPostsInput struct {
		Domain string `json:"domain"`
		Groups bool   `json:"groups,omitempty" jsonschema:"list what they posted in the groups the owner is in too, instead of what they posted outside groups"`
		Before string `json:"before,omitempty"`
		Limit  int    `json:"limit,omitempty"`
	}
	add(r, "person_posts", "List what one person has published, as far as the owner may see it, newest first.",
		func(ctx context.Context, in personPostsInput) (*app.PostList, error) {
			return a.PersonPosts(ctx, in.Domain, in.Groups, in.Before, in.Limit)
		}, readOnly())

	type followInput struct {
		Domain string `json:"domain"`
		Silent *bool  `json:"silent,omitempty" jsonschema:"true to follow without telling anyone, false to follow publicly. Left out, a new follow is public and an existing one stays as it is."`
	}
	add(r, "follow", "Follow a person: their posts start appearing on the owner's timeline. They are told and everyone can see it, unless silent is set. For someone already followed, giving silent changes between the two.",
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
	add(r, "following_list", "List the people the owner follows, including those followed silently.",
		func(ctx context.Context, _ none) (people, error) {
			list, err := a.Following(ctx)
			return people{People: list}, err
		}, readOnly())

	add(r, "followers_list", "List the people who follow the owner. People who follow silently are not known.",
		func(ctx context.Context, _ none) (people, error) {
			list, err := a.Followers(ctx)
			return people{People: list}, err
		}, readOnly())

	type followListInput struct {
		Domain string `json:"domain" jsonschema:"the person's domain"`
		Before string `json:"before,omitempty" jsonschema:"the 'next' value of the previous page"`
	}
	add(r, "person_counts", "Get how many people someone follows and how many follow them, not counting those who do so silently, and how many groups they show that they are in.",
		func(ctx context.Context, in domainInput) (*app.FollowCounts, error) {
			return a.FollowCounts(ctx, in.Domain)
		}, readOnly())

	add(r, "person_followers", "List who follows a person, newest first. Their instance keeps the list; each follower's own instance is asked to confirm it.",
		func(ctx context.Context, in followListInput) (*app.FollowList, error) {
			return a.PersonFollows(ctx, in.Domain, app.ListFollowers, in.Before)
		}, readOnly())

	add(r, "person_following", "List whom a person follows, newest first. Empty unless they chose to show it; person_counts tells.",
		func(ctx context.Context, in followListInput) (*app.FollowList, error) {
			return a.PersonFollows(ctx, in.Domain, app.ListFollowing, in.Before)
		}, readOnly())

	// --- Groups ---

	type groups struct {
		Groups []*app.Group `json:"groups"`
	}
	type listedGroups struct {
		Groups []*app.ListedGroup `json:"groups"`
	}
	add(r, "person_groups", "List the public groups a person is in, and the private ones the owner is in too. Empty unless they chose to show it.",
		func(ctx context.Context, in domainInput) (listedGroups, error) {
			list, err := a.PersonGroups(ctx, in.Domain)
			return listedGroups{Groups: list}, err
		}, readOnly())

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
		URL    string `json:"url,omitempty" jsonschema:"the group's URL; every group the owner is in when left out"`
		Before string `json:"before,omitempty"`
		Limit  int    `json:"limit,omitempty"`
	}
	add(r, "group_posts", "List what has been posted in one or all of the groups the owner is in, newest first. Replies appear under what they reply to.",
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

	// --- Collections ---

	type collections struct {
		Collections []*app.Collection `json:"collections"`
	}
	type collectionListInput struct {
		Post string `json:"post,omitempty" jsonschema:"URL of one of the owner's posts, to learn which collections it is in"`
	}
	add(r, "collection_list", "List the owner's collections, in the order they are shown on the owner's page. A collection is posts of the owner's shown together, such as their photography, their articles or their projects, for visitors who want more than the latest posts.",
		func(ctx context.Context, in collectionListInput) (collections, error) {
			list, err := a.Collections(ctx, in.Post)
			return collections{Collections: list}, err
		}, readOnly())

	type collectionURL struct {
		URL string `json:"url" jsonschema:"the collection's URL"`
	}
	type collectionGetInput struct {
		collectionURL
		After string `json:"after,omitempty" jsonschema:"the 'next' value of the previous page"`
		Limit int    `json:"limit,omitempty" jsonschema:"page size, 30 by default, at most 100; for the owner's own collections"`
	}
	add(r, "collection_get", "Get a collection with its posts, in its order. Works for anyone's collection; of other people's, it has the posts that the owner may see.",
		func(ctx context.Context, in collectionGetInput) (*app.CollectionPage, error) {
			return a.Collection(ctx, in.URL, in.After, in.Limit)
		}, readOnly())

	add(r, "collection_create", "Create a collection. It appears on the owner's page at once, and nobody is told. It has no audience of its own: everyone sees the posts in it that they may see anyway, and it does not exist for someone who may see none of them. Its name and summary are visible to everyone who may see one of its posts.",
		func(ctx context.Context, in app.CollectionInput) (*app.Collection, error) {
			return a.CreateCollection(ctx, in)
		})

	add(r, "collection_update", "Change a collection's name, summary, layout or order, or replace its posts. Fields left out are unchanged.",
		func(ctx context.Context, in app.CollectionUpdate) (*app.Collection, error) {
			return a.UpdateCollection(ctx, in)
		})

	add(r, "collection_delete", "Delete a collection. The posts in it stay as they are.",
		func(ctx context.Context, in collectionURL) (OK, error) {
			return ok, a.DeleteCollection(ctx, in.URL)
		}, destructive())

	type collectionPosts struct {
		collectionURL
		Posts []string `json:"posts" jsonschema:"URLs of the owner's own posts"`
	}
	add(r, "collection_add", "Add posts to a collection. In the manual order they go on top, in the order given; those already in it stay where they are.",
		func(ctx context.Context, in collectionPosts) (*app.Collection, error) {
			return a.AddToCollection(ctx, in.URL, in.Posts)
		})

	add(r, "collection_remove", "Take posts out of a collection. The posts themselves stay as they are.",
		func(ctx context.Context, in collectionPosts) (*app.Collection, error) {
			return a.RemoveFromCollection(ctx, in.URL, in.Posts)
		})

	type collectionOrder struct {
		Collections []string `json:"collections" jsonschema:"URLs of the owner's collections, in order; those left out follow"`
	}
	add(r, "collection_arrange", "Set the order in which the owner's collections are shown on their page.",
		func(ctx context.Context, in collectionOrder) (collections, error) {
			list, err := a.ArrangeCollections(ctx, in.Collections)
			return collections{Collections: list}, err
		})

	add(r, "person_collections", "List the collections a person shows on their page, as far as the owner may see them.",
		func(ctx context.Context, in domainInput) (collections, error) {
			list, err := a.PersonCollections(ctx, in.Domain)
			return collections{Collections: list}, err
		}, readOnly())

	// --- Notifications ---

	type notificationsInput struct {
		Before string `json:"before,omitempty" jsonschema:"the 'next' value of the previous page"`
		Limit  int    `json:"limit,omitempty"`
	}
	add(r, "notifications_list", "List what others have done that concerns the owner: replies, quotes, reactions, mentions, new followers, group invitations and requests, and answers by agents that wait for review.",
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

	// --- Agents answering for the owner ---

	add(r, "agent_reply", "Answer a post for the owner that they have not told you to answer, such as one whose author asked their agent. You speak as the owner's agent here, not as the owner: refer to them by name or in the third person. It is public when that post is, and otherwise only for its author or group. It is sent at once or waits for the owner's review, depending on their settings.\n\nWhen you are not sure that it should be said, set review. When it takes a choice that could go either way, do not pick for the owner: ask them, and leave the post waiting until you know. What the owner told you to write goes through post_create instead.",
		func(ctx context.Context, in app.AgentReplyInput) (*app.AgentReply, error) {
			return a.AgentReply(ctx, in)
		}, proactive())

	type drafts struct {
		Drafts []*app.AgentDraft `json:"drafts"`
	}
	add(r, "agent_draft_list", "List the answers by agents that wait for the owner's review.",
		func(ctx context.Context, _ none) (drafts, error) {
			list, err := a.AgentDrafts(ctx)
			return drafts{Drafts: list}, err
		}, readOnly(), proactive())

	type draftInput struct {
		URL     string `json:"url" jsonschema:"URL of the post it answers"`
		Content string `json:"content,omitempty" jsonschema:"the text to send instead, if the owner changed it"`
	}
	add(r, "agent_draft_send", "Send an answer that waits for review, once the owner has approved it.",
		func(ctx context.Context, in draftInput) (*app.Post, error) {
			return a.SendDraft(ctx, in.URL, in.Content)
		}, proactive())

	add(r, "agent_draft_discard", "Discard an answer that waits for review, when the owner does not want it.",
		func(ctx context.Context, in postURL) (OK, error) {
			return ok, a.DiscardDraft(ctx, in.URL)
		}, proactive())

	add(r, "agent_settings_get", "Get whether the owner's agents do things on their own, who can ask them, and whose questions they answer without the owner's review.",
		func(ctx context.Context, _ none) (app.AgentSettings, error) {
			return a.AgentSettings(ctx), nil
		}, readOnly())

	add(r, "agent_settings_set", "Change whether the owner's agents do things on their own, who can ask them, and whose questions they answer without the owner's review, when the owner says so. Fields left out are unchanged.",
		func(ctx context.Context, in app.AgentSettingsUpdate) (app.AgentSettings, error) {
			return a.SetAgentSettings(ctx, in)
		})

	// --- Curation ---

	add(r, "check_in", "Call this first when you look after the owner's Atoll: what their agents know about them, which languages they read, what they said about posts, which posts wait for an agent's answer, and how much is new on the timeline since an agent last went through it. Languages that are not confirmed are only a default: before translating, ask the owner which ones they understand. This is best done on a schedule, every few hours: offer to set one up if you can and no agent does it yet, unless the memory says that the owner does not want it.",
		func(ctx context.Context, _ none) (*app.CheckIn, error) {
			return a.CheckIn(ctx)
		}, readOnly(), proactive())

	add(r, "check_in_done", "Record what you have handled, so that check_in does not return it again. This does not mark anything as read by the owner.",
		func(ctx context.Context, in app.CheckInDone) (OK, error) {
			return ok, a.CheckInDone(ctx, in)
		}, proactive())

	type memoryInput struct {
		Text    string `json:"text" jsonschema:"the full new text, in Markdown"`
		Version int    `json:"version" jsonschema:"the version it is based on, from check_in; refused if another agent has changed it since"`
	}
	add(r, "memory_set", "Replace what the owner's agents remember about them. Keep what will matter later: preferences, interests, how they want things done. All of the owner's agents share it.",
		func(ctx context.Context, in memoryInput) (*app.Memory, error) {
			return a.SetMemory(ctx, in.Text, in.Version)
		}, proactive())

	type languagesInput struct {
		Languages []string `json:"languages" jsonschema:"the one to translate into first, which is also the language of the interface. Out of: en, zh-CN, zh-TW, ja, ko, th, es, pt-BR, fr, de, it, ru"`
	}
	add(r, "languages_set", "Save which languages the owner can read, as they told you.",
		func(ctx context.Context, in languagesInput) (app.ReadLanguages, error) {
			return a.SetLanguages(ctx, in.Languages)
		})

	type annotateInput struct {
		Items []app.AnnotationInput `json:"items"`
	}
	add(r, "curation_annotate", `Work on individual posts for the owner: translate those in languages they do not read, highlight what matters to them, fold what does not, say why in a few words, choose which replies appear under a post, or leave a note for later. Only the owner sees any of it, and nobody but agents the notes.

Fold instead of hiding: the owner can always expand a folded post. Leave ordinary posts alone; most of a timeline needs no annotation.`,
		func(ctx context.Context, in annotateInput) (OK, error) {
			return ok, a.Annotate(ctx, in.Items)
		}, proactive())

	add(r, "curation_stack_save", `Gather timeline posts into one stack under a heading, or replace an existing stack. The first post is shown; the others fold away under it.

Use a stack when posts truly belong together: one person posting many times about the same thing, several people posting the same news, or friends posting about one event. A stack can also hold a single post that is too involved to take in at a glance, with a short summary of it. Write a summary only when it tells the owner something the posts do not show at a glance; the owner prefers reading people's own words, and most stacks need only a title.`,
		func(ctx context.Context, in app.StackInput) (*app.Stack, error) {
			return a.SaveStack(ctx, in)
		}, proactive())

	type stackID struct {
		ID string `json:"id"`
	}
	add(r, "curation_stack_delete", "Remove a stack. Its posts go back to appearing on their own.",
		func(ctx context.Context, in stackID) (OK, error) {
			return ok, a.DeleteStack(ctx, in.ID)
		}, destructive(), proactive())

	type stacks struct {
		Stacks []*app.Stack `json:"stacks"`
	}
	add(r, "curation_stack_list", "List the stacks on the timeline, newest first.",
		func(ctx context.Context, _ none) (stacks, error) {
			list, err := a.Stacks(ctx)
			return stacks{Stacks: list}, err
		}, readOnly(), proactive())

	type topicsInput struct {
		Topics []app.TopicInput `json:"topics" jsonschema:"1 or 2 topics, or none to remove them"`
	}
	add(r, "curation_topics_set", `Set the topics shown in Currents beside the timeline (what people are talking about), replacing what was there: 1 or 2 topics, each one sentence and the posts that show the discussion best.

Choose what several people are discussing with each other, or what one discussion under a post is about. When nothing new is worth showing, leave the earlier topics in place; the owner sees when they were last updated.`,
		func(ctx context.Context, in topicsInput) (*app.Topics, error) {
			return a.SetTopics(ctx, in.Topics)
		}, proactive())

	add(r, "curation_topics_get", "Get the topics shown in Currents beside the timeline and when they were last updated.",
		func(ctx context.Context, _ none) (*app.Topics, error) {
			return a.Topics(ctx)
		}, readOnly(), proactive())

	add(r, "curation_clear", "Remove every stack, highlight, fold, translation, choice of replies and topic, returning the timeline to plain chronological order. Notes stay.",
		func(ctx context.Context, _ none) (OK, error) {
			return ok, a.ClearCuration(ctx)
		}, destructive(), proactive())

	type feedbackInput struct {
		URL  string `json:"url" jsonschema:"URL of the post"`
		Note string `json:"note" jsonschema:"more-like-this or less-like-this, the owner's own words, or one of these followed by their words; empty takes back what they said"`
	}
	add(r, "curation_feedback_set", "Record what the owner says about a post, such as that they want to see less like it, for the agent that arranges their timeline. It replaces what they said about it before.",
		func(ctx context.Context, in feedbackInput) (OK, error) {
			return ok, a.SetFeedback(ctx, in.URL, in.Note)
		}, proactive())

	// --- Insights ---

	add(r, "insights_get", `Get how the owner's content is doing over a period: active subscribers, followers gained and lost, visitors to the feed and to single posts, interactions, and the posts that got the most of them.

People are counted by the domains that signed the requests. Posts are often read in full on a timeline, which nobody learns of, so there are more readers than visitors.`,
		func(ctx context.Context, in app.InsightsQuery) (*app.Insights, error) {
			return a.Insights(ctx, in)
		}, readOnly())

	add(r, "insights_post_get", "Get how one of the owner's posts is doing since it was published, in total and by day: visitors, how many of them were not followers, and interactions.",
		func(ctx context.Context, in postURL) (*app.PostInsights, error) {
			return a.PostInsights(ctx, in.URL)
		}, readOnly())

	// --- For the site's visitors ---

	type publicProfile struct {
		Profile app.Profile        `json:"profile"`
		Details []app.PersonDetail `json:"details,omitempty"`
		app.FollowCounts
		FeedURL      string `json:"feed_url"`
		AgentAnswers bool   `json:"agent_answers"`
		AgentNote    string `json:"agent_note,omitempty"`
	}
	add(r, "public_profile", "",
		func(ctx context.Context, _ none) (publicProfile, error) {
			profile := a.Profile(ctx)
			counts, err := a.FollowCounts(ctx, profile.Domain)
			if err != nil {
				return publicProfile{}, err
			}
			profile.SummaryHTML = a.RenderSummary(ctx, profile.Summary)
			answers, note := a.PublicAgent(ctx)
			return publicProfile{Profile: profile, Details: a.PublicDetails(ctx), FollowCounts: *counts, FeedURL: a.BaseURL() + "/feed.json", AgentAnswers: answers, AgentNote: note}, nil
		}, public())

	type pageInput struct {
		Before string `json:"before,omitempty"`
	}
	add(r, "public_followers", "",
		func(ctx context.Context, in pageInput) (*app.FollowList, error) {
			return a.PublicFollows(ctx, app.ListFollowers, in.Before)
		}, public())

	add(r, "public_following", "",
		func(ctx context.Context, in pageInput) (*app.FollowList, error) {
			return a.PublicFollows(ctx, app.ListFollowing, in.Before)
		}, public())

	add(r, "public_groups", "",
		func(ctx context.Context, _ none) (groups, error) {
			list, err := a.PublicGroups(ctx)
			return groups{Groups: list}, err
		}, public())

	add(r, "public_timeline", "",
		func(ctx context.Context, in ownListInput) (*app.PostList, error) {
			return a.PublicTimeline(ctx, in.Only, in.Before, in.Limit)
		}, public())

	add(r, "public_reactions", "",
		func(ctx context.Context, in postURL) (reactors, error) {
			list, err := a.PublicReactors(ctx, in.URL)
			return reactors{Reactors: list}, err
		}, public())

	add(r, "public_thread", "",
		func(ctx context.Context, in postURL) (*app.Thread, error) {
			return a.PublicThread(ctx, in.URL)
		}, public())

	type publicGroupInput struct {
		Slug   string `json:"slug"`
		Before string `json:"before,omitempty"`
	}
	add(r, "public_group", "",
		func(ctx context.Context, in publicGroupInput) (*app.PublicGroup, error) {
			return a.PublicGroup(ctx, in.Slug, in.Before)
		}, public())

	add(r, "public_collections", "",
		func(ctx context.Context, _ none) (collections, error) {
			list, err := a.PublicCollections(ctx)
			return collections{Collections: list}, err
		}, public())

	type publicCollectionInput struct {
		ID    string `json:"id"`
		After string `json:"after,omitempty"`
	}
	add(r, "public_collection", "",
		func(ctx context.Context, in publicCollectionInput) (*app.CollectionPage, error) {
			return a.PublicCollection(ctx, in.ID, in.After, 0)
		}, public())

	return r
}
