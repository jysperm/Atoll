# Atoll Protocol

This document specifies how Atoll instances talk to each other. It is what a third-party implementation needs to interoperate. The API between an instance and its owner's clients (web, mobile, MCP) is not part of it; see `API.md`.

This is version 1 of the protocol. The design it builds on is in `DESIGN.md`.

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
  "atoll": 1,
  "domain": "alice.example",
  "name": "Alice",
  "summary": "Climber, cook, compiler engineer.",
  "avatar": "https://alice.example/media/avatar.jpg"
}
```

- `atoll` is the protocol version, a whole number. See Versions and Extensions.
- `domain` must equal the host the document was fetched from.
- `redirect_to`, `moved_to` and `moved_from`, all optional, name other domains. See Pointing to Another Domain.
- Unknown members must be ignored. This rule applies to every JSON document in the protocol.

### Pointing to Another Domain

A domain can point to another one in two independent ways.

**`redirect_to`**: use the other domain instead of this one. It applies at the moment a person looks up or adds a domain, for example to follow it or to invite it to a group. The client then continues with the other domain as if that had been entered, and the redirecting domain is not recorded anywhere.

- A domain that does nothing else needs no instance. A static file is enough, and it may leave out `domain`: `{ "atoll": 1, "redirect_to": "alice.example" }`
- Redirects can be chained. A client gives up after a few (Atoll follows five).
- It does not affect those who already follow the redirecting domain, nor signatures, item ids or group membership.

**`moved_to`**: the owner now publishes from the other domain. It is a notice for people who follow this one: their instances show it and offer to follow the new domain.

The new domain confirms the move by listing the old one in `moved_from` of its own instance document:

```json
{ "atoll": 1, "domain": "old.example", "name": "Alice", "moved_to": "alice.example" }
{ "atoll": 1, "domain": "alice.example", "name": "Alice", "moved_from": ["old.example"] }
```

- A move that is not confirmed is ignored. Otherwise a domain could send its followers to someone who has nothing to do with it.
- Either side takes the move back by removing its part.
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
| `/posts/{id}` | The page of an item; also the item's URL |
| `/posts/{id}.json` | The item itself |
| `/groups/{slug}` | The page of a group; also the group's URL |
| `/groups/{slug}.json` | The group document |
| `/webmention` | All notifications |
| `/gyre/…` | Discovery |

An item or a group has one URL, which is its page. With `.json` added it is its data.

When there is no such item or group, or the requester may not see it, the answer to the `.json` address is a `404` with exactly this body, naming the item's id or the last part of the group's URL:

```json
{ "error": "item k3v9x0mq7d2a not found" }
{ "error": "group climbing not found" }
```

A `404` with any other body says nothing about the item or group. It may come from a proxy in front of an instance that is down.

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
    { "url": "https://alice.example/media/7f3a.jpg", "mime_type": "image/jpeg" }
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

`tags`, as in JSON Feed, says in a few words what the item is about. Receivers keep at most 10.

`content_text` is the content, in Markdown (CommonMark with the GitHub Flavored Markdown extensions). `@domain` in it mentions a person. Instances keep and pass on the Markdown and render it only to show it; raw HTML in it is untrusted, so the rendering must be sanitized. `content_html` is a rendering for feed readers that do not know Atoll; Atoll receivers ignore it.

Members of `_atoll`, all optional:

- `type`: a hint for rendering. Defined values are `note` (the default), `article` (long form, has a `title`), `reaction`, `follow` and `status` (a change to the author's personal status). An item of an unknown type is shown as far as possible, like a `note`, and the reader is told that the type is not supported. Types that start with `x-`, such as `x-recipe`, are free for anyone to use and will never be defined here. They are shown like a `note`, without such a hint.
- `visibility`: `public` (the default) or `restricted`. It tells the reader whether the item was served to them because of who they are. It does not say who else can see the item. Any other value is treated as `restricted`.
- `group`: the URL of the group the item is posted in.
- `refs`: what the item refers to. Each entry has a `rel` and a `url`.
- `replies`: the replies and reactions to the item. See Reply Lists.
- `disclosed`: `true` on a reaction that is public. See Reactions.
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
- A reaction that was taken back leaves no marker, since it has no content to speak of. It is gone from the feed, and asking for it by `id` returns `404`. The target's author learns of it through Webmention and takes it off the reply list.
- A subscriber that finds a public reaction in a feed can fetch the target from its author and show it to its owner. This takes the place of a repost. Since nothing in the feed says that a reaction was taken back, the subscriber asks for the reaction by `id` again when its owner looks at the target, and forgets it on a `404`.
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
- Someone who follows without wanting it known publishes no such item and sends no Webmention. They only pull the feed.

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
- The list is complete for the requester, and replaces any earlier one. Numbers are not sent: readers count the entries. They count one reaction per domain. The list is what the author says: a reader that wants to be sure fetches the reaction from its own domain.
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

- The item was published, edited or deleted. Deleted items appear as markers, except for reactions and follows, which are just gone. This is the time of the change on the author's instance, not `date_published`: history imported today is new today.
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

A Webmention can get lost, for example while the receiver is down for long. The receiver may therefore verify what it recorded again at any time. Atoll does so for the replies and reactions to an item when its author opens it, and for the followers when the owner looks at them, for each at most once every five minutes.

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
  "atoll": 1,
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

### Group Content

A member posts in a group by publishing an item with `group` set. Each member's instance pulls every other member's feed with the `group` parameter. Replies to a group item are posted in the same group.

## Discovery

Discovery, code-named Gyre, finds public items by what they are about. It is optional, and independent of the rest: it uses no signatures, and an instance that does not take part answers `404` under `/gyre/`.

It is a distributed hash table. A model turns texts into vectors, so that texts about similar things have vectors close to each other, and the space of vectors is divided into cells. Each cell is kept by a few instances, chosen by their domains. An instance tells the keepers of a cell that it has items there; they read and embed the items themselves. A search asks the keepers of the cells closest to what is searched for.

### Networks

A network is what instances have to agree on to find each other's items:

- The model. At present this is `multilingual-e5-small-neutral`: the vector is the normalized mean of the last layer of `multilingual-e5-small` over all tokens, of 384 dimensions, without its components along the directions in `internal/embed/e5.languages`, and normalized again. The model otherwise puts texts of one language close together, whatever they are about. The file holds orthogonal unit vectors one after another, as little-endian 32-bit floats.
- The cells: the unit vector at the centre of each, with every component multiplied by 127 and rounded to a signed byte, one after another. The cells of Atoll's networks are in `internal/gyre/networks`.
- How many cells an item goes into, at present 3.

A network's id is the first 16 hexadecimal digits of the SHA-256 of the model's name, the number of cells an item goes into (four bytes, little-endian) and the cells. The cells are trained anew from time to time, which makes a new network. An instance can be in several networks at once, and should stay in an old one until few are left there.

Vectors are exchanged as unit vectors with every component multiplied by 127 and rounded to a signed byte, in base64. The closest cells are those whose centres have the largest dot product with the vector.

The text an item is embedded from is its `title`, its `tags` joined with `, `, and its `content_text`, each trimmed, those that are empty left out, joined with line feeds, and cut to the first 1000 Unicode code points. As the model requires, `passage: ` is put before it, and `query: ` before what is searched for. Items that are public and not a reaction, a follow or another action are in the index, if this text is not empty.

### Finding Instances

Domains and cells have keys in one space: the SHA-256 of `node:` and the domain, and of `cell:` and the cell's number as four bytes, big-endian. How far apart two keys are is their XOR, read as a number. The keepers of a cell in a network are the 5 instances in that network closest to it, on different registrable domains as far as there are enough.

`GET /gyre/nodes.json?near={key}`, with the key in hexadecimal, returns the networks an instance is in, and up to 40 others it knows, the closest to the key first:

```json
{
  "networks": ["5d1f0c9a7be24310"],
  "nodes": [{ "domain": "bob.example", "networks": ["5d1f0c9a7be24310"] }]
}
```

To find the keepers of a cell, an instance asks the closest instances it knows for closer ones, until there are none. What one instance says about another is only a hint: an instance is taken to be in a network when it says so itself.

### Announcing Items

`GET /gyre/posts.json?network={id}&cells={numbers}&after={id}` lists an instance's own items in some cells of a network, the numbers separated by commas. If there is a next page, `after` is in the answer.

```json
{
  "posts": [{ "id": "k3v9x0mq7d2a", "modified": "2026-12-12T09:41:00Z", "cells": [17, 203] }],
  "after": "k3v9x0mq7d2a"
}
```

An instance tells the keepers of a cell to read this list when an item enters the cell, changes or leaves it, and otherwise every 3 days:

```
POST /gyre/announce
{ "domain": "alice.example", "cells": { "5d1f0c9a7be24310": [17, 203] } }
```

The answer is `202`. The keeper reads the list from that domain, so it does not matter who sent the announcement.

- It fetches new and changed items from the same domain, without a signature, and computes their vectors. An item is kept only in cells that are in fact among the closest to it, with some tolerance, because vectors differ slightly between processors.
- It drops items that are no longer in the list, and those that have not been renewed for 7 days.
- It may limit how much it takes from one registrable domain. Atoll takes 500 new items a day.

### Searching

```
POST /gyre/search
{ "networks": ["5d1f0c9a7be24310"], "vector": "…", "since": "2026-12-10T00:00:00Z", "limit": 50 }
```

`since` and `limit` are optional; `since` leaves out items that entered the index earlier. The answer has the closest of all items the instance keeps, whatever their cell, and of its own:

```json
{ "results": [{ "domain": "bob.example", "id": "9qz4jy6bs0fp", "score": 0.87 }] }
```

Atoll asks up to 16 instances, keepers of the closest cells first, and up to twice as many if that finds too little. `score` is the cosine of the two vectors, but only the word of the instance asked. The searcher fetches the items from their authors, also without a signature, before it shows them, and computes the score itself.

## Security Notes

- Instances fetch URLs supplied by others (Webmention sources, domains). They must refuse addresses that are not on the public internet.
- A signature is valid for a limited time and for one method and URL, and travels over HTTPS, so a captured signature is of little use.
- The instances a search asks learn what is searched for, roughly, and from which address.
- Restricted content is protected only in transit and by the instances that receive it. A receiving instance can keep or leak what it was served.

## Versions and Extensions

- The protocol version goes up by one with every change that older implementations cannot fully show or handle, a new item type included. It has nothing to do with the version of Atoll, the program.
- An older implementation makes the best of what a newer one sends, whatever its version: it ignores the members and `rel` values it does not know, and treats unknown types and visibilities as described under Items.
- A newer implementation knows what older versions can do, so incompatibility is for it to deal with. Where it cannot work with an older instance, it tells its own user.
