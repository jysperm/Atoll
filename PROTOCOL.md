# Atoll Protocol

This document specifies how Atoll instances talk to each other. It is what a third-party implementation needs to interoperate. The API between an instance and its owner's clients (web, mobile, MCP) is not part of it.

Status: draft 0.1. The design it builds on is in `DESIGN.md`.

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
  "atoll": "0.1",
  "domain": "alice.example",
  "name": "Alice",
  "summary": "Climber, cook, compiler engineer.",
  "avatar": "https://alice.example/media/avatar.jpg"
}
```

- `atoll` is the protocol version.
- `domain` must equal the host the document was fetched from.
- Unknown members must be ignored. This rule applies to every JSON document in the protocol.

### Paths

Every instance serves the protocol at the same fixed paths. They cannot be configured.

| Path | Purpose |
|---|---|
| `/.well-known/atoll` | Instance document |
| `/.well-known/http-message-signatures-directory` | Public keys |
| `/atoll/feed` | All reading of content: the feed, group content, and single items with their replies |
| `/atoll/group` | Group documents |
| `/atoll/webmention` | All notifications |

Item and group URLs are chosen by each instance.

### Keys

An instance publishes its public keys as a JWKS at `https://{domain}/.well-known/http-message-signatures-directory`, as the Web Bot Auth draft defines. Atoll instances use Ed25519 keys.

To rotate a key, an instance publishes the new key alongside the old one, starts signing with the new one, then removes the old one. The domain is the authority: whatever keys it currently serves are the valid ones.

### Signed Requests

A signed request carries three headers:

```
Signature-Agent: sig="https://alice.example/.well-known/http-message-signatures-directory"
Signature-Input: sig=("@method" "@target-uri" "signature-agent";key="sig");created=1765500000;expires=1765500300;keyid="poqkLGiymh_W0uP6PZFw-dvez3QJT5SolqXBCW38r0U";tag="web-bot-auth"
Signature: sig=:…:
```

Beyond the draft's requirements, Atoll requires:

- The signature covers `@method`, `@target-uri` and the `Signature-Agent` member.
- `expires` is at most 5 minutes after `created`.
- A request with a body also sends `Content-Digest` and covers it.

The receiver takes the domain from `Signature-Agent`, fetches that domain's key directory, and verifies the signature. The requester's identity is that domain. The directory is cached under normal HTTP caching rules; when a `keyid` is not in the cached copy, the receiver fetches it again before rejecting.

A request with an invalid signature is rejected with `401`. A request with no signature is anonymous, and sees only public content.

## Content

### Items

A piece of content is a JSON Feed item.

- `id` is the item's identifier. It is the URL the item was first published at, and it never changes. The host of an `id` must be the domain the item was fetched from; a receiver discards items for which it is not.
- `url` is where the item can be fetched now. Today it equals `id`. Keeping the two apart leaves room for an instance to move to a new domain later: old items keep their ids, and only `url` changes.

```json
{
  "id": "https://alice.example/p/42",
  "url": "https://alice.example/p/42",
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
      { "rel": "reply", "url": "https://bob.example/p/7" }
    ]
  }
}
```

Times are RFC 3339 and may carry fractional seconds. The standard JSON Feed fields carry the content itself, so any item is readable by a client that knows nothing about its type.

`content_text` is the content, in Markdown (CommonMark with the GitHub Flavored Markdown extensions). `@domain` in it mentions a person. Instances keep and pass on the Markdown and render it only to show it; raw HTML in it is untrusted, so the rendering must be sanitized. `content_html` is a rendering for feed readers that do not know Atoll; Atoll receivers ignore it.

Members of `_atoll`, all optional:

- `type`: a hint for rendering. Defined values are `note` (the default), `article` (long form, has a `title`), `reaction` and `status` (a change to the author's personal status). Unknown values are treated as `note`.
- `visibility`: `public` (the default) or `restricted`. It tells the reader whether the item was served to them because of who they are. It does not say who else can see the item.
- `group`: the URL of the group the item is posted in.
- `refs`: what the item refers to. Each entry has a `rel` and a `url`.
- `deleted`: `true` when the item has been deleted. See Deletion.

Defined `rel` values:

| `rel` | Meaning | `url` is |
|---|---|---|
| `reply` | A reply to, or comment on, something | An item, or any web page |
| `reaction` | A reaction. See Reactions | An item |
| `quote` | The item quotes something | An item, or any web page |
| `mention` | The item is addressed to a person | `https://{domain}/` |
| `follow` | The author follows a person | `https://{domain}/` |
| `unfollow` | The author no longer follows a person | `https://{domain}/` |
| `invite` | A group owner invites a person | A group |
| `join` | The author joins, or asks to join, a group | A group |
| `leave` | The author leaves a group | A group |

Unknown `rel` values are ignored. A referenced item is never copied into the referring item: readers fetch it from its own domain.

An item that exists only to carry a `follow`, `unfollow`, `invite`, `join` or `leave` reference has empty content. Its audience is normally just the party concerned, so it is not served to anyone else, and clients need not display it.

A change of state is always a new item, never the deletion of an earlier one: leaving a group is a `leave` item, not the removal of the `join` item. For one author and one target, the most recent of `join` and `leave`, or of `follow` and `unfollow`, is the one in effect.

### Reactions

A reaction is an item whose `type` is `reaction`, whose `content_text` is a single emoji, and whose `refs` hold one `reaction` reference:

```json
{
  "id": "https://bob.example/p/9",
  "content_text": "💯",
  "_atoll": {
    "type": "reaction",
    "disclosed": true,
    "refs": [{ "rel": "reaction", "url": "https://alice.example/p/40" }]
  }
}
```

- An author has at most one reaction per target, and none on their own items. Changing the emoji or its visibility edits the item; taking the reaction back deletes it.
- Without `disclosed`, a reaction is private: its audience is the target's author alone, who does not pass on that it exists.
- `disclosed: true` makes it public, within the target's own audience. For a public target the reaction is a public item, and for a target in a group it is posted in that group. When the target is restricted in another way, only its author knows who may see it: the reaction's audience stays the author, whose instance passes it on through the reply list and the counts.
- A subscriber that finds a public reaction in a feed can fetch the target from its author and show it to its owner. This takes the place of a repost.
- Other emoji than the ones an implementation offers are valid.

### Fetching One Item

`GET /atoll/feed?id={id}` returns a JSON Feed document whose `items` holds that one item. The request goes to the domain in the item's `url`. An item the requester may not see, and an item that does not exist, both return `404`.

An item fetched this way also carries its reply list. See Reply Lists.

### Deletion

A deleted item stays in place as a marker, so that others can learn its state from its id:

```json
{
  "id": "https://alice.example/p/40",
  "url": "https://alice.example/p/40",
  "content_text": "",
  "date_modified": "2026-12-12T10:02:00Z",
  "_atoll": { "deleted": true }
}
```

- The content, attachments and references are erased. Only the id and the time of deletion remain.
- The marker is served to those who could see the item before it was deleted, both when fetching the item and in responses to `since`. It is kept permanently.
- Narrowing an item's audience is not announced to those who lose access. Copies they already hold stay as they are. To withdraw an item, the author deletes it and publishes it again.
- Markers are left out of feed responses that have no `since` parameter, so ordinary feed readers do not show them.

### Media

Attachment and image URLs are on the author's domain. Media of a restricted item needs a signed request and gets the same access check as the item. A reader's instance fetches such media on its owner's behalf.

## Feed

### Requests

`GET /atoll/feed` returns a JSON Feed 1.1 document, newest item first.

- An anonymous request returns public items. The response is an ordinary JSON Feed that any feed reader can subscribe to.
- A signed request also returns the restricted items the requester may see.

Query parameters:

- `group`: a group URL; may be repeated. The response then holds only items posted in those groups. Without it, the response holds only items not posted in any group.
- `since`: an RFC 3339 time. The response holds only what is new since then. See Incremental Sync.
- `id`: an item id. The response holds that one item. See Fetching One Item.

Older items are reached through `next_url`, as JSON Feed defines.

### Access Rules

The author chooses each item's audience. An item is served when the audience is one of:

- Everyone.
- The people the author follows, and the requester is one of them.
- Specific domains, and the requester is one of them.
- A group's members, and the requester is one.

Posting in a group and choosing an audience are separate things. An item posted in a private group has that group's members as its audience. An item posted in a public group is public. An ordinary item, not posted in any group, can also have a group's members as its audience; it then appears on the author's own timeline, visible to those members only.

A feed never reveals that something was withheld. A requester asking for a group they are not a member of gets the same response as if the author had posted nothing there.

### Incremental Sync

A subscriber asks for what is new with `since={time}`, and decides itself how far back to ask. The response holds the items for which either of these happened at or after that time:

- The item was published, edited or deleted. Deleted items appear as markers. This is the time of the change on the author's instance, not `date_published`: history imported today is new today.
- The requester gained access to the item: the author followed them, or the author's instance learned that they are a member of the group. Someone who gains access therefore receives earlier items too.

Times are by the clock of the instance that answers. The response is a feed like any other, newest item first by `date_published`, with further pages in `next_url`.

A subscriber first fetches the feed without `since`, as far back as it wants to show. After that it asks for everything since it began its previous successful fetch, and somewhat earlier (Atoll uses an hour) to allow for differing clocks. It may therefore receive an item again; an item replaces any earlier copy with the same `id`.

Subscribers should poll every few minutes.

### Counts

A feed response carries the number of replies and public reactions of the author's items, in an `_atoll` object next to `items`:

```json
"_atoll": {
  "counts": [
    { "id": "https://alice.example/p/40", "replies": 3, "reactions": { "💯": 2, "😂": 1 } }
  ]
}
```

- It covers the items in the response. With `since`, it also covers items whose numbers changed at or after that time, whether or not they are in `items`: a new reply or reaction is not a change to the item.
- The numbers are what the requester may know of. Private reactions and hidden replies are not included, and nothing indicates that there are any to others than the author.
- An entry replaces what the subscriber had for that item.

## Notification

### Sending

When an item refers to a URL on another instance, the author's instance sends, as the Webmention specification defines:

```
POST /atoll/webmention
Content-Type: application/x-www-form-urlencoded

source=https://alice.example/p/42&target=https://bob.example/p/7
```

The request is signed, and the signer must be the domain of `source`. The receiver responds `202` and verifies in the background.

The sender sends the Webmention again whenever the source item is edited or deleted.

### Verifying

A Webmention carries only the two URLs. It says that `source` refers to `target`, not how. The receiver fetches `source` as an item, with a signed request, checks that its `refs` contain `target`, and reads the kind of interaction from that entry's `rel`. A new kind of interaction is therefore a new `rel` value, with no change to the endpoint. For this to work on a restricted item, the item's audience must include the receiver.

- If the check passes, the receiver records the reference: a reply or reaction under the target item, a mention for its owner, a follow or unfollow, an invitation, or a join or leave.
- If the item is deleted, or no longer refers to `target`, the receiver removes the reply, reaction or mention it recorded.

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

### Reply Lists

There is no separate request for replies. When an item is fetched by `id`, its `_atoll` object carries the references the author's instance has recorded for it:

```json
"_atoll": {
  "replies": [
    { "url": "https://alice.example/p/42", "rel": "reply", "date": "2026-12-12T09:30:00Z" }
  ]
}
```

- The list holds links only, except that a public reaction also has its `emoji`. Readers fetch each reply from its own domain.
- It is left out when the item appears in a feed listing, so a new reply does not count as a change to the item.
- The author can hide entries.
- A restricted reply is listed only to members of the group it was posted in and to its own author. A public reaction is listed to everyone who may see the item, and a private one to nobody.
- An entry from outside Atoll has `rel` set to `mention` and carries a `title`.

## Groups

### Group Document

A group is identified by a URL on its owner's domain. `GET /atoll/group?id={group URL}`, sent to that domain, returns:

```json
{
  "atoll": "0.1",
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

- `visibility`: `public` or `private`. It governs the group's content.
- `join`: `invite`, or `request` when people may ask to join.
- The rest of the group document is public, including for private groups.

### Members

`members` is the list of member domains. When the owner has restricted the list to members, it is present only in responses to signed requests from members.

The owner's list is the authority on who is a member. Members' instances cache it to decide who may fetch group content. When a requester is not in the cached list, the instance refreshes the list before refusing.

### Joining and Leaving

Membership changes use items and Webmention, like every other interaction.

- **Invite**: the owner publishes an item with an `invite` reference to the group and a `mention` reference to the invited person, restricted to that person, and sends a Webmention to `https://{invitee}/`.
- **Join**: a person publishes an item with a `join` reference to the group, and sends a Webmention to the group URL. The owner's instance adds them if they were invited. In a group with `join: request`, the owner approves first.
- **Leave**: the member publishes an item with a `leave` reference to the group, and sends a Webmention to the group URL. The owner's instance removes them.
- **Remove**: the owner takes the member off the list.

A person learns they have been added or removed from the member list itself.

### Group Content

A member posts in a group by publishing an item with `group` set. Each member's instance pulls every other member's feed with the `group` parameter. Replies to a group item are posted in the same group.

## Security Notes

- Instances fetch URLs supplied by others (Webmention sources, domains, media). They must refuse addresses that are not on the public internet.
- A signature is valid for a short time and for one method and URL, so a captured signature is of little use.
- Restricted content is protected only in transit and by the instances that receive it. A receiving instance can keep or leak what it was served.

## Extending the Protocol

- New `type` and `rel` values, new members of `_atoll` and of the documents, and new endpoints can be added without a version change. Implementations ignore what they do not know.
- The `atoll` version changes only for incompatible changes.
