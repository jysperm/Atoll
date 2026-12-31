# Atoll Protocol

This document specifies how Atoll instances communicate with each other. It covers what a third-party implementation needs to interoperate. The API between an instance and its owner's clients (web, MCP) is not part of it; see `API.md`.

This is version **5** of the protocol. The design it builds on is in `DESIGN.md`.

## Overview

The protocol has three building blocks:

1. **Identity**: an instance is identified by its domain. It publishes a public key on the domain and signs its outgoing requests.
2. **Feed**: an instance publishes its content as a JSON Feed that others pull. The same feed returns more items to a signed requester who is allowed to see them.
3. **Notification**: when content refers to something on another instance, the author's instance tells the other side with a Webmention. The receiver fetches the content to verify it.

Everything else is built from these. Replies, reactions, follows, and group invitations, joins and leaves are all items that reference a URL, announced by Webmention. A group is a document on its owner's domain plus a member list.

Existing specifications used:

- RFC 9421 (HTTP Message Signatures), in the profile of the IETF Web Bot Auth draft, `draft-ietf-webbotauth-httpsig-protocol-01`. The draft is still changing, so this document states the format in full, and Atoll moves to later revisions deliberately.
- JSON Feed 1.1, with an `_atoll` extension object.
- W3C Webmention, with signed requests.

## Identity

An identity is a host name, such as `alice.example`. Subdomains are identities of their own. Instances are served over HTTPS on port 443.

### Instance Document

`GET https://{domain}/.well-known/atoll` returns the instance document:

```json
{
  "atoll": 5,
  "powered_by": "Atoll (jysperm/Atoll)",
  "domain": "alice.example",
  "name": "Alice",
  "summary": "Climber, cook, [compiler engineer](https://alice.example/work).",
  "avatar": "https://alice.example/media/avatar.jpg"
}
```

- `atoll` is the protocol version, a whole number. See Versions and Extensions.
- `powered_by` names the software implementation, optionally with its version (for example `Atoll/0.2.0`). Other implementations should use their own name rather than copying this one.
- `domain` must equal the host the document was fetched from.
- `profile`, optional, is the URL of the owner's profile page on this domain when it is not at `/` (such as `https://alice.example/profile`). It must be on the same domain, and is left out when the profile page is at `/`. Protocol references such as `follow` and `mention` still use `https://{domain}/`.
- `summary`, optional, is a few lines in Markdown, as in `content_text`. The same goes for the `summary` of a group and of a collection. Readers may show only simple formatting: Atoll shows links, mentions, emphasis, inline code and lists, and of anything else the text.
- `redirect_to`, `moved_to` and `moved_from`, all optional, name other domains. See Pointing to Another Domain.
- Unknown members must be ignored. This rule applies to every JSON document in the protocol.

### Pointing to Another Domain

A domain can point to another one in two independent ways.

**`redirect_to`**: use the other domain instead of this one. It applies at the moment a person looks up or adds a domain, for example to follow it or to invite it to a group. The client then continues with the other domain as if that had been entered, and the redirecting domain is not recorded anywhere.

- A domain that does nothing else needs no instance. A static file is enough, and it may leave out `domain`: `{ "atoll": 5, "redirect_to": "alice.example" }`
- Redirects can be chained. A client limits how many it follows (Atoll: five).
- It does not affect those who already follow the redirecting domain, nor signatures, item ids or group membership.

**`moved_to`**: the owner now publishes from the other domain. It is a notice for people who follow this one: their instances show it and offer to follow the new domain.

The new domain confirms the move by listing the old one in `moved_from` of its own instance document:

```json
{ "atoll": 5, "domain": "old.example", "name": "Alice", "moved_to": "alice.example" }
{ "atoll": 5, "domain": "alice.example", "name": "Alice", "moved_from": ["old.example"] }
```

- A move that is not confirmed is ignored. Otherwise a domain could direct its followers to an unrelated domain.
- Either side revokes the move by removing its part.
- The old domain stays valid. Its profile and items are shown as before, and its feed is still pulled.
- Nothing is transferred. Follows, group memberships and content stay with the old domain, and each follower decides whether to follow the new one.

### Paths

Every instance serves the protocol at the same fixed paths. They cannot be configured.

| Path | Purpose |
|---|---|
| `/.well-known/atoll` | Instance document |
| `/.well-known/http-message-signatures-directory` | Public keys |
| `/feed.json` | The feed, including what is posted in groups |
| `/followers.json` | Who follows the owner |
| `/following.json` | How many people the owner follows, and optionally who |
| `/profile.json` | The owner's profile details |
| `/posts/{id}` | The page of an item; also the item's URL |
| `/posts/{id}.json` | The item itself |
| `/groups.json` | The public groups the owner shows that they are in |
| `/groups/{slug}` | The page of a group; also the group's URL |
| `/groups/{slug}.json` | The group document |
| `/collections.json` | The owner's collections |
| `/collections/{id}` | The page of a collection; also the collection's URL |
| `/collections/{id}.json` | The items of a collection |
| `/webmention` | All notifications |
| `/discovery/…` | Discovery, optional |

An item, a group or a collection has one URL, which is its page. With `.json` added it is its data.

When there is no such item, group or collection, or the requester may not see it, the answer to the `.json` address is a `404` with exactly this body, naming the id of the item or collection, or the last part of the group's URL:

```json
{ "error": "item k3v9x0mq7d2a not found" }
{ "error": "group climbing not found" }
{ "error": "collection 7hq2mz0c4xvd not found" }
```

A `404` with any other body says nothing about what was asked for. It may come from a proxy in front of an instance that is down.

### Keys

An instance publishes its public keys as a JWKS at `https://{domain}/.well-known/http-message-signatures-directory`, as the Web Bot Auth draft defines. Atoll instances use Ed25519 keys.

To rotate a key, an instance publishes the new key alongside the old one, starts signing with the new one, then removes the old one. The domain is the authority: whatever keys it currently serves are the valid ones.

### Signed Requests

A signed request carries three headers:

```
Signature-Agent: sig="https://alice.example/.well-known/http-message-signatures-directory"
Signature-Input: sig=("@method" "@target-uri" "signature-agent";key="sig");created=1765500000;expires=1765501800;keyid="poqkLGiymh_W0uP6PZFw-dvez3QJT5SolqXBCW38r0U";tag="web-bot-auth"
Signature: sig=:…:
```

Beyond the draft's requirements, Atoll requires:

- The signature covers `@method`, `@target-uri` and the `Signature-Agent` member.
- `expires` is at most 30 minutes after `created`.
- A request with a body also sends `Content-Digest` and covers it.

The receiver takes the domain from `Signature-Agent`, fetches that domain's key directory, and verifies the signature. The requester's identity is that domain. The directory is cached under normal HTTP caching rules; when a `keyid` is not in the cached copy, the receiver fetches it again before rejecting.

A request with an invalid signature is rejected with `401`. A request with no signature is anonymous, and sees only public content.

### User-Agent

Requests to Atoll protocol endpoints carry the implementation's name (as in `powered_by`) and `protocol/{version}` in `User-Agent`:

```
User-Agent: Atoll (jysperm/Atoll) protocol/5
```

## Content

### Items

A piece of content is a JSON Feed item.

- `id` identifies the item on its author's domain, and never changes. It is a random string of up to 64 letters, digits, `-` and `_` that cannot be guessed. Atoll uses 12 random characters, about 60 bits.
- `url` is always `https://{domain}/posts/{id}`. Everything that refers to an item uses its URL: `refs`, reply lists and Webmention.

The domain of an item is the one it was fetched from. A receiver builds the URL from that domain and the `id`, and does not rely on `url`, so an instance cannot pass off an item as someone else's.

```json
{
  "id": "k3v9x0mq7d2a",
  "url": "https://alice.example/posts/k3v9x0mq7d2a",
  "content_text": "Agreed, and the **north face** is even better.",
  "content_html": "<p>Agreed, and the <strong>north face</strong> is even better.</p>",
  "date_published": "2026-12-12T09:30:00Z",
  "date_modified": "2026-12-12T09:41:00Z",
  "attachments": [
    {
      "url": "https://alice.example/media/7f3a.jpg",
      "mime_type": "image/jpeg",
      "_atoll": {
        "width": 4032,
        "height": 3024,
        "thumbnails": [{ "url": "https://alice.example/media/7f3a.1200.jpg", "size": 1200 }]
      }
    }
  ],
  "_atoll": {
    "type": "note",
    "visibility": "restricted",
    "group": "https://carol.example/groups/climbing",
    "refs": [
      { "rel": "reply", "url": "https://bob.example/posts/9qz4jy6bs0fp" }
    ]
  }
}
```

Times are RFC 3339 and may carry fractional seconds. The standard JSON Feed fields carry the content itself, so any item is readable by a client that knows nothing about its type.

`content_text` is the content, in Markdown (CommonMark with the GitHub Flavored Markdown extensions). `@domain` in it mentions a person. Instances keep and pass on the Markdown and render it only to show it; raw HTML in it is untrusted, so the rendering must be sanitized. `content_html` is a rendering for feed readers that do not know Atoll; Atoll receivers ignore it.

`_atoll` of an attachment is optional, as are its members: `width` and `height` in pixels, as the image is shown, and `thumbnails`, smaller copies of a large image in any number of sizes, where `size` is the longer side in pixels. The author's instance makes them, and readers choose by size.

Members of an item's `_atoll`, all optional:

- `type`: a hint for rendering. Defined values are `note` (the default), `article` (long form, has a `title`), `reaction` and `follow`. An item of an unknown type is shown as far as possible, like a `note`, and the reader is told that the type is not supported. Types that start with `x-`, such as `x-recipe`, are free for anyone to use and will never be defined here. They are shown like a `note`, without such a hint.
- `visibility`: `public` (the default) or `restricted`. It tells the reader whether the item was served to them because of who they are. It does not say who else can see the item. Any other value is treated as `restricted`.
- `group`: the URL of the group the item is posted in.
- `refs`: what the item refers to. Each entry has a `rel` and a `url`.
- `replies`: the replies and reactions to the item. See Reply Lists.
- `disclosed`: `true` on a reaction that is public. See Reactions.
- `assisted`: the author marks the item as published with the help of AI or automation. An object, whose optional `by` names the tool or model as the author wants readers to see it: plain text on one line, such as `{ "by": "Claude Opus 5.5" }`. `{}` is the mark without a name. Ignored on items that are not listed, such as reactions and follows.
- `location`: where the item is from or about, such as `{ "label": "Kamakura, Japan", "latitude": 35.3192, "longitude": 139.5467 }`. `label` is plain text in the author's words, not necessarily the name of a place. `latitude` and `longitude` are in degrees (WGS 84) and always appear together. At least one of `label` and the coordinates is present.
- `warning`: what the author warns of before the content is shown: `spoiler`, `nudity`, `violence`, `sensitive`, or any other plain text, shown as it is. Readers see the content only when they ask for it.
- `agents`: whether the author wants automatic answers from other people's agents: `ask` or `none`. See Agents.
- `deleted`: `true` when the item has been deleted. See Deletion.

Defined `rel` values:

| `rel` | Meaning | `url` is |
|---|---|---|
| `reply` | A reply to, or comment on, something | An item, or any web page |
| `reaction` | A reaction. See Reactions | An item |
| `quote` | The item quotes something | An item, or any web page |
| `mention` | The item is addressed to a person | `https://{domain}/` |
| `follow` | The author follows a person. See Follows | `https://{domain}/` |
| `invite` | A group owner invites a person | A group |
| `join` | The author joins, or asks to join, a group | A group |
| `leave` | The author leaves a group | A group |

Unknown `rel` values are ignored. A referenced item is never copied into the referring item: readers fetch it from its own domain.

An item that exists only to carry an `invite`, `join` or `leave` reference has empty content. Its audience is the one party concerned: the person invited, or the owner of the group joined or left. It is not served to anyone else, also when the group is public, and clients need not display it.

Leaving a group is a new `leave` item, not the removal of the `join` item. For one author and one group, the most recent of the two is the one in effect.

### Reactions

A reaction is an item whose `type` is `reaction`, whose `content_text` is a single emoji, and whose `refs` hold one `reaction` reference:

```json
{
  "id": "4zb5kazqkzhk",
  "content_text": "💯",
  "_atoll": {
    "type": "reaction",
    "disclosed": true,
    "refs": [{ "rel": "reaction", "url": "https://alice.example/posts/t8w2hn5r1c6e" }]
  }
}
```

- An author has at most one reaction per target, and none on their own items. Changing the emoji or its visibility edits the item; taking the reaction back removes it.
- Without `disclosed`, a reaction is private: its audience is the target's author alone, who does not pass on that it exists.
- `disclosed: true` makes it public, within the target's own audience. For a public target the reaction is a public item, and for a target in a group it is posted in that group. When the target is restricted in another way, only its author knows who may see it: the reaction's audience stays the author, whose instance passes it on through the reply list. Such a reaction is in no feed but the one served to that author. When it is asked for by `id`, however, it is served to anyone: the id cannot be guessed, so whoever has it got it from a reply list, and can check the entry this way.
- A removed reaction leaves no marker. It no longer appears in the feed, and requesting it by `id` returns `404`. The target's author learns of it through Webmention and takes it off the reply list.
- A subscriber that finds a public reaction in a feed can fetch the target from its author and show it to its owner. This takes the place of a repost. Since the feed does not indicate that a reaction was removed, the subscriber requests the reaction by `id` again when its owner views the target, and discards its copy on a `404`.
- Other emoji than the ones an implementation offers are valid.

### Follows

A follow is a public item whose `type` is `follow`, with empty content and one `follow` reference:

```json
{
  "id": "m1x7gd3v8k5t",
  "content_text": "",
  "date_published": "2026-12-12T09:30:00Z",
  "_atoll": {
    "type": "follow",
    "refs": [{ "rel": "follow", "url": "https://alice.example/" }]
  }
}
```

- It is in no feed and has no page. It is served by `id`, to anyone.
- Unfollowing removes it. Like a reaction it leaves no marker: asking for it returns `404`, and the person followed learns of it through Webmention. Following again is a new item.
- For a follow that is not disclosed, no such item is published and no Webmention is sent. The follower's instance only pulls the feed.

`GET /followers.json` and `GET /following.json` list the follows of others that the owner's instance has recorded, and the owner's own:

```json
{
  "total": 3021,
  "items": [
    { "domain": "bob.example", "url": "https://bob.example/posts/m1x7gd3v8k5t", "date": "2026-12-12T09:30:00Z" }
  ],
  "next_url": "https://alice.example/followers.json?before=…"
}
```

- `domain` is the other person, and `url` the follow item, which is always on the follower's domain. Entries are newest first, with further pages in `next_url` as in a feed.
- `total` is the number of entries on all pages together. Follows that were not published are in neither.
- The list of followers is always complete, so anyone can count it, and can check an entry by fetching its `url`. A list of followers without entries means no followers, whatever `total` says.
- In `/following.json`, `items` is optional. Without it the owner only says how many people they follow.
- Both are the same for everyone, so requests need no signature.

### Agents

An agent can answer an item automatically on behalf of a person. The `agents` field of an item states whether its author wants such answers. An item without it is addressed to people. The value also applies to all replies below the item, until the same author sets another one further down.

- `ask`: the author requests an answer from the agents of the people the item mentions or replies to. They are not required to answer.
- `none`: the author wants the conversation to continue between people, without automatic answers from agents on either side.

Whether a person's agent answers the requester is stated by `ask_agent` in `/profile.json`. See Profile.

### Reply Lists

Wherever an item appears, in a feed or fetched by `id`, its author's instance lists the replies and reactions to it that it has recorded (see Notification):

```json
"_atoll": {
  "replies": [
    { "url": "https://bob.example/posts/m1x7gd3v8k5t", "rel": "reply", "date": "2026-12-12T09:30:00Z" },
    { "url": "https://carol.example/posts/4zb5kazqkzhk", "rel": "reaction", "emoji": "💯", "date": "2026-12-12T09:32:00Z" }
  ]
}
```

- The list holds links only, except that a reaction also has its `emoji`. Readers fetch each reply from its own domain.
- The list is complete for the requester, and replaces any earlier one. Numbers are not sent: readers count the entries. They count one reaction per domain. The list is a claim by the author's instance: to verify a reaction, a reader fetches it from its own domain.
- An instance may cut off a very long list (Atoll lists 1000 entries per item).
- A change to the list is not a change to the item, so `date_modified` stays. It does bring the item into responses to `since`.
- The author can hide entries.
- A restricted reply is listed only to members of the group it was posted in and to its own author. A public reaction is listed to everyone who may see the item. A private one is listed to nobody, and nothing indicates to others that there are any.
- An entry from outside Atoll has `rel` set to `mention` and carries a `title`.

### Fetching One Item

The item's URL with `.json` added returns the item, in the same form as in a feed:

```
GET https://alice.example/posts/k3v9x0mq7d2a.json
```

An item the requester may not see, and an item that does not exist, both return `404`. The one exception is a public reaction to a restricted item; see Reactions.

### Deletion

A deleted item stays in place as a marker, so that others can learn its state from its id. Reactions and follows are the exception; see there.

```json
{
  "id": "t8w2hn5r1c6e",
  "url": "https://alice.example/posts/t8w2hn5r1c6e",
  "content_text": "",
  "date_modified": "2026-12-12T10:02:00Z",
  "_atoll": { "deleted": true }
}
```

- The marker has no content, attachments or references, only the id and the time of deletion.
- The marker is served to those who could see the item before it was deleted, both when fetching the item and in responses to `since`. It is kept permanently.
- Narrowing an item's audience is not announced to those who lose access. Copies they already hold stay as they are. To withdraw an item, the author deletes it and publishes it again.
- Markers are left out of feed responses that have no `since` parameter, so ordinary feed readers do not show them.

## Feed

### Requests

`GET /feed.json` returns a JSON Feed 1.1 document, newest item first.

- An anonymous request returns public items. The response is an ordinary JSON Feed that any feed reader can subscribe to.
- A signed request also returns the restricted items the requester may see.

Query parameters:

- `group`: a group URL; may be repeated. The response then holds only items posted in those groups. Without it, the response holds only items not posted in any group.
- `since`: an RFC 3339 time. The response holds only what is new since then. See Incremental Sync.

Older items are reached through `next_url`, as JSON Feed defines. Pages vary in length: an instance may end one early to keep the response small.

### Access Rules

The author chooses each item's audience. An item is served when the audience is one of:

- Everyone.
- The people the author follows, and the requester is one of them.
- Specific domains, and the requester is one of them.
- A group's members, and the requester is one.

Posting in a group and choosing an audience are separate things. An item posted in a private group has that group's members as its audience. An item posted in a public group is public. An ordinary item, not posted in any group, can also have a group's members as its audience; it then appears on the author's own timeline, visible to those members only.

A feed never reveals that something was withheld. A requester asking for a group they are not a member of gets the same response as if the author had posted nothing there.

### Incremental Sync

A subscriber asks for what is new with `since={time}`, and decides itself how far back to ask. The response holds the items for which any of these happened at or after that time:

- The item was published, edited or deleted. Deleted items appear as markers, except for reactions and follows, which leave none. This is the time of the change on the author's instance, not `date_published`: imported history counts as new at the time of the import.
- The item's reply list changed: there is a new reply or public reaction, or one is gone.
- The requester gained access to the item: the author followed them, or the author's instance learned that they are a member of the group. Someone who gains access therefore receives earlier items too.

Times are by the clock of the instance that answers. The response is a feed like any other, newest item first by `date_published`, with further pages in `next_url`.

A subscriber first fetches the feed without `since`, as far back as it wants to show. After that it asks for everything since it began its previous successful fetch, and somewhat earlier (Atoll uses an hour) to allow for differing clocks. It may therefore receive an item again; an item replaces any earlier copy with the same `id` from the same domain.

Subscribers should poll every few minutes.

## Notification

### Sending

When an item refers to a URL on another instance, the author's instance sends, as the Webmention specification defines:

```
POST /webmention
Content-Type: application/x-www-form-urlencoded

source=https://alice.example/posts/k3v9x0mq7d2a&target=https://bob.example/posts/9qz4jy6bs0fp
```

The request is signed, and the signer must be the domain of `source`. The receiver responds `202` and verifies in the background.

The sender sends the Webmention again whenever the source item is edited or deleted.

### Verifying

A Webmention carries only the two URLs. It says that `source` refers to `target`, not how. The receiver fetches `source` as an item, with a signed request, checks that its `refs` contain `target`, and reads the kind of interaction from that entry's `rel`. A new kind of interaction is therefore a new `rel` value, with no change to the endpoint. For this to work on a restricted item, the item's audience must include the receiver.

- If the check passes, the receiver records the reference: a reply or reaction under the target item, a mention for its owner, a follow, an invitation, or a join or leave. A follow that is restricted is ignored, since the list of followers is public.
- If the item is deleted, no longer refers to `target`, or is answered with the instance's own `404` (see Paths), the receiver removes the reply, reaction, mention or follow it recorded.

A Webmention can be lost, for example during a long outage of the receiver. The receiver may therefore verify what it recorded again at any time. Atoll does so for the replies and reactions to an item when its author opens it, and for the followers when the owner views them, for each at most once every five minutes.

### Outside Atoll

Atoll interoperates with ordinary Webmention on sites that are not Atoll instances. This applies to public content only.

Sending to an outside site:

- When the target is not on an Atoll instance, the sender finds the Webmention endpoint the way the Webmention specification defines.
- An outside receiver verifies by reading the HTML at `source`. So the HTML an instance serves at a public item's `url` contains the item's content and a link to each URL in `refs`, marked up with microformats2.

Receiving from an outside site:

- Item pages advertise the endpoint with a `Link` header, `rel="webmention"`.
- A Webmention with no signature is treated as coming from outside Atoll. The receiver verifies it the standard way, by fetching `source` as HTML and looking for a link to `target`.
- It is recorded as a plain link with the page's title, and appears in the reply list only after the owner approves it.
- An outside Webmention can only mention or reply. It cannot follow, invite, join or leave.

## Groups

### Group Document

A group is identified by its URL on its owner's domain, `https://{owner}/groups/{slug}`. The owner chooses the slug when creating the group: up to 64 lowercase letters, digits and `-`. It never changes; the group's `name` can. The URL with `.json` added returns the group document:

```json
{
  "atoll": 5,
  "id": "https://carol.example/groups/climbing",
  "name": "Climbing",
  "summary": "Weekend trips around the bay.",
  "icon": "https://carol.example/media/climbing.png",
  "owner": "carol.example",
  "visibility": "private",
  "join": "invite",
  "members": ["carol.example", "alice.example"]
}
```

- `visibility`: `public` or `private`. It governs the group's content and who may see the group at all.
- `join`: `invite`, or `request` when people may ask to join, which only a public group can allow.
- The document of a private group is served only to signed requests from its members and from people with an open invitation. To anyone else the group does not exist: its page and document answer `404`, and a Webmention to it is refused like one to an unknown target.

### Members

`members` is the list of member domains. In a private group, or when the owner has restricted the list to members, it is present only in responses to signed requests from members.

The owner's list is the authority on who is a member. Members' instances cache it to decide who may fetch group content. When a requester is not in the cached list, the instance refreshes the list before refusing.

### Joining and Leaving

Membership changes use items and Webmention, like every other interaction. Each of these items is visible only to the one person who needs it. Other members learn of a change from the member list.

- **Invite**: the owner publishes an item with an `invite` reference to the group and a `mention` reference to the invited person, visible only to that person, and sends a Webmention to `https://{invitee}/`.
- **Join**: a person publishes an item with a `join` reference to the group, visible only to the group's owner, and sends a Webmention to the group URL. The owner's instance adds them if they were invited. In a group with `join: request`, the owner approves first.
- **Leave**: the member publishes an item with a `leave` reference to the group, visible only to the group's owner, and sends a Webmention to the group URL. The owner's instance removes them.
- **Remove**: the owner takes the member off the list.

A person learns they have been added or removed from the member list itself.

### Groups of a Person

`GET /groups.json` lists the public groups the owner runs or is a member of, if they choose to show their groups:

```json
{
  "groups": [{ "url": "https://carol.example/groups/climbing" }]
}
```

- Without `groups` the owner does not show their groups; an empty list means that none of them is public.
- It is the same for everyone, so requests need no signature and private groups are never in it. The private groups a reader shares with the owner are for the reader's instance to add: it knows them from their member lists. It does so only when `groups` is present.
- It holds URLs only. The name of a group is in its document.
- Membership in this list is self-declared. Readers can verify it against `members` in the group document, which is missing when the group keeps its list to members.

### Group Content

A member posts in a group by publishing an item with `group` set. Each member's instance pulls every other member's feed with the `group` parameter. Replies to a group item are posted in the same group, so only members can reply. The author's instance does not record a reply from someone who is not a member, and refreshes its copy of the member list before deciding so.

## Collections

A collection is a selection of the owner's own items, shown together. It has no audience of its own: a requester gets the items in it that they may see, and to someone who may see none of them the collection does not exist. An item posted in a private group is included only for members of that group. Creating or changing a collection sends no Webmention and changes no item.

`GET /collections.json` lists the collections that exist for the requester, in the order the owner gave them:

```json
{
  "collections": [
    {
      "id": "7hq2mz0c4xvd",
      "url": "https://alice.example/collections/7hq2mz0c4xvd",
      "name": "Photography",
      "summary": "Mostly mountains.",
      "layout": "photos",
      "count": 42,
      "images": ["https://alice.example/media/7f3a.1200.jpg"],
      "titles": ["The north face at dawn"]
    }
  ]
}
```

- `id` follows the rules for the id of an item, and the URL is always `https://{domain}/collections/{id}`.
- `layout` says how the owner wants the items shown: `photos` (a wall of the pictures in them), `cards` (cards of equal size), `list` (a line or two about each) or `timeline` (in full, as on a timeline). A reader treats any other value as `list`.
- `count`, `images` and `titles` cover the items that the requester may see. The last two are optional and make a cover: a few pictures, and the titles or opening words of the first items.

`GET /collections/{id}.json` returns the items as a JSON Feed, in the order the owner chose, which need not be by time. Its `title` is the name, and the entry above is in `_atoll.collection`. Further pages are in `next_url`, on the same address.

Items read from a collection are not part of the author's feed for the reader: reading a collection does not add them to a timeline.

## Profile

`GET /profile.json` returns details about the owner beyond the instance document:

```json
{
  "details": [
    { "field": "alt-name", "value": "Ally" },
    { "field": "gender", "value": "female" },
    { "field": "birthday", "value": "1990-05-14", "visibility": "restricted" },
    { "field": "location", "value": "Lisbon, Portugal" },
    { "field": "hometown", "value": "Bristol, United Kingdom" },
    { "field": "timezone", "value": "Europe/Lisbon" },
    { "field": "job-title", "value": "Compiler engineer" },
    { "field": "company", "value": "Acme" },
    { "field": "school", "value": "University of Bristol" },
    { "field": "major", "value": "Computer Science" },
    { "field": "language", "value": "en" },
    { "field": "language", "value": "pt" },
    { "field": "link", "value": "https://github.com/alice" },
    { "field": "link", "value": "mailto:alice@example.com" },
    { "field": "x-favourite-crag", "label": "Favourite crag", "value": "Sintra, Portugal" }
  ],
  "ask_agent": { "note": "Usually answers within minutes." }
}
```

- Details are in the order the owner gave them, and a field may appear any number of times.
- Each detail has an audience of its own, as an item has (see Access Rules). The response holds the details the requester may see, and `visibility` is as for an item.
- Values are free text, except: `gender` is `male`, `female` or any other text, shown as it is; `birthday` is a year, a month and day (`--05-14`) or a date; `timezone` is a name from the IANA time zone database; `language` is a BCP 47 tag; `link` is a URL.
- Fields that start with `x-`, followed by lowercase letters, digits and `-`, are free for anyone to use and will never be defined here. Such a detail carries a `label`, shown as its name. Other unknown fields are ignored.
- `ask_agent` is present when the owner's agent answers questions from the requester (see Agents). Its optional `note` is a single line of plain text in which the owner describes the agent.

## Discovery

Instances can keep an index of public items together, through which anyone finds items by what they are about. This is optional and independent of the rest. It has a protocol and a version of its own: see `DISCOVERY.md`. An instance that does not take part answers `404` under `/discovery/`.

## Security Notes

- Instances fetch URLs supplied by others (Webmention sources, domains). They must refuse addresses that are not on the public internet.
- A signature is valid for a limited time and for one method and URL, and travels over HTTPS, so a captured signature is of little use.
- Restricted content is protected only in transit and by the instances that receive it. A receiving instance can keep or leak what it was served.

## Versions and Extensions

- The protocol version goes up by one with every change that noticeably affects older implementations or requires telling versions apart. It has nothing to do with the version of Atoll, the program.
- An older implementation accepts what a newer one sends, whatever its version: it ignores the members and `rel` values it does not know, and treats unknown types and visibilities as described under Items.
- A newer implementation knows what older versions can do, so it is responsible for handling incompatibility. Where it cannot work with an older instance, it tells its own user.
