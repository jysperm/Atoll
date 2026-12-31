# Atoll Design

Atoll is a decentralized social network. Each person runs their own instance (this project) under their own domain.

This is the authoritative design document: what Atoll is, how it is designed, and the trade-offs behind the design. The protocol between instances is specified in `PROTOCOL.md`, that of discovery in `DISCOVERY.md`, and the API for clients is described in `API.md`.

## Background

The project owner set out to build a social network with no central service, used with the help of AI. The owner's summary of what matters:

- Decentralized: the domain is the identity and the means of authentication, and users fully own their data.
- Groups, including private groups, and privacy control for ordinary content.
- Agent Native: users maintain content together with their agents, and agents can shape how the timeline is displayed.

## Principles

- Atoll should be simple, easy to deploy and maintain, and easy to modify. It is an open source project.
- The protocol should be simple but extensible. Third-party clients are not ruled out.
- Simplicity comes before configurability.
- Users are expected to use the platform with AI assistance.
- The web interface and the website are in English and the most widely used other languages. A translation says what the text means the way a native speaker would, not word by word. Both start in English whatever the browser prefers. The owner chooses the language of the interface, at setup or in Settings, and the instance keeps it, along with the other languages the owner reads; the website has a choice of its own, kept in the visitor's browser, and the same addresses in every language. Documents in the repository, API errors, the command line and MCP are in English only.

## Identity and Federation

- Each person deploys one instance. The domain itself is the identity and the means of authentication: the instance publishes a public key on the domain and signs its outgoing requests with the private key (RFC 9421).
- A domain can redirect to another one. This is deliberately light: someone adding or searching for the domain gets the other one directly, as if the first had been skipped.
- A domain can also say that its owner has moved to another one, which the new domain confirms. Followers see this and are guided to follow the new domain, while the old one is still shown as usual. Atoll does not carry out the move: follows, groups and content are not transferred.
- The domain of an instance is set on the command line only. It belongs to the deployment and hardly ever changes, so it is not among the settings in the interface.
- Both sides of a move can be set in the instance. Redirecting cannot: a domain that only redirects usually runs no Atoll, only a static file.
- Signed requests use the wire format of the IETF Web Bot Auth draft, not a format of Atoll's own. The draft is still changing, so `PROTOCOL.md` states the format in full.
- Publishing follows a pull model similar to RSS, using JSON Feed. Subscriptions are kept on the subscriber's own instance.
- A subscriber asks for what is new since a time of its own choosing, and the author's instance answers with what has changed, or become visible to that subscriber, since then. The author's instance keeps no record of what each subscriber has. An earlier design used opaque cursors into a change log; it was more complicated, and missed content a reader gained access to later.
- There is no push. Other people's new content appears after the next poll; replies and mentions are announced at once through Webmention. Feeds are polled every five minutes for now.
- Information that is already held is brought up to date when the user looks at it, with a minimum interval and a limit on the number of requests, rather than by going through everything old regularly in the background. Opening one's own post, for example, checks whether the replies and reactions to it still exist. The background pulls only what is new.
- An item or a group has one address, which is its page; with `.json` added it is its data. The feed is at `/feed.json`, and one endpoint receives all notifications. A new kind of interaction is a new kind of reference, not a new endpoint. An instance has its domain to itself, so paths need no prefix, and they are spelled out rather than abbreviated. They are fixed by the protocol, not configurable per instance.

## Data Ownership

- An item is identified by its author's domain and a random id. The id does not repeat the domain, and the path of an item's URL is the same on every instance, so each can be derived from the other.
- A user has full control over what they publish. Data is stored on their own instance and published through their own domain, which is the authority for it. It can be edited or deleted at any time.
- Almost all access control is based on domain identity. Individual pieces of content are not signed or encrypted.
- Content received from a third party therefore cannot be verified, so content is always fetched from its author's domain. Quotes and reactions are references.
- Deletion and editing are best-effort: copies already cached by other instances cannot be recalled.
- Deleted content is replaced by a marker without the content, so other instances can track the deletion by its id. The author's own instance keeps the content, hidden, since the owner prefers not to delete data. The marker is part of what the author has published, so it is kept for good. Reactions and follows are the exception: they have no content to speak of, so one that is taken back is simply gone. The owner wants the deletion mechanism kept simple; this outweighs covering more cases. Accordingly, narrowing who can see something is not propagated to those who lose access: to withdraw content, the author deletes it and publishes it again.
- Media files have no access control of their own, whatever the audience of the content they belong to: anyone who has a file's address can load it. Addresses cannot be guessed, and the files of deleted content are no longer served.

## Content and Interactions

- Content is free-form. Short text, long blog posts, images and comments on something (other Atoll content or an external link) all count as content.
- A post of a kind that the reader's version of Atoll does not know is still shown as far as possible, with a note that it is not supported yet. A friend's post one cannot see in full is a strong reason to update.
- Text is Markdown. It is stored and exchanged as Markdown, and agents read and write it as such; it becomes HTML only when it is finally shown. A post with a title is an article, and `@domain` in the text mentions that person. What is said about a person, a group or a collection is Markdown as well, but only links, mentions, emphasis, inline code and lists show as such, so that it stays a few lines and does not look like a post.
- Attachments are images, video and audio, kept as uploaded. Large images also get a smaller copy, which is shown everywhere but when a picture is opened by itself. The author's instance makes it, once for all readers.
- An author can mark a post as published with the help of AI or automation, and name the tool or model. The mark is voluntary. There is one mark, not one for help with the content and another for help with posting: in Atoll most posts go through an agent, the two are hard to tell apart, and the name says the rest. An agent marks what it publishes with its own name unless the owner says otherwise.
- An author can say where a post is from or about. It is a label in their own words, not necessarily the name of a place, coordinates that lead to a map, or both. In the interface the coordinates are those of where the author is, only when they ask for it and only to about 100 metres. Sharing a particular shop or place is a different matter: that is a quote of its page on a map, shown as a card.
- An author can warn of what a post contains, by one of a few common reasons (spoilers, nudity, violence, or sensitive without saying why) or in their own words. Readers see the title and the warning, and the content when they ask for it. Until then the content is blurred beyond recognition but keeps its size and outlines, so that they know what to expect. This holds wherever a post appears, also in quotes, notifications, collections and link previews.
- Only quotes are shown as cards under a post; ordinary links in the text stay plain links. A quoted Atoll post is shown as an embedded post (when the reader may see it), and a quoted web page is shown with what its page says of itself (title, description, picture), fetched by each reader's instance with the picture left on the linked site. The protocol places no limit on the number of quotes; Atoll shows the first as a full card and any others as compact two-line cards without pictures.
- An interaction such as a reply is a new piece of content published by the replier that references the original. The original author is notified through Webmention. Light interactions are content too.
- The author's instance compiles the Webmentions it receives into a reply list for each piece of content. The list is part of the item wherever it is served, so a feed is complete by itself; the larger size is accepted for that. The list holds links only; the replies themselves are fetched from the repliers' domains. The author can hide replies in the list.
- The light interaction is a reaction: one emoji per person on each item of someone else's, picked from a short set that also covers disagreement, anger and fear.
- A reaction is anonymous by default: only the item's author sees it and who it came from. The person who reacted can then make it public. Only public reactions are counted and shown to others; the names appear on hover. Public never reaches further than the item itself: in a private group it means the group's members. For content limited to some people, the public reaction stays out of feeds, but anyone who has its link can load it, so everyone the content's author shows it to can check it. This is why ids are random strings that cannot be guessed.
- There are no reposts. Making a reaction public takes their place: it brings the item to the people who follow whoever reacted, whichever emoji it is.
- The author's instance collects every reply and reaction, so the numbers are shown as they are, not as lower bounds. The author's instance states no numbers: readers count the links in the list. Opening the names of who reacted checks each with the person's own instance, with a minimum interval. One that is not confirmed is marked, not hidden. The mark tells apart a failed verification, where that instance does not have the reaction, from one that cannot be verified, because the instance cannot be reached. An item whose list changed since the last pull is sent again, older items too.
- Following someone is public by default, as on most social networks, and notifies them. A user can also follow quietly: the other side is not told, and it is in no public number or list. Their server still receives the signed requests for the feed.
- Everyone can see how many people someone follows and is followed by. What matters is that the number of followers can be checked, since claiming to follow more people than one does gains nothing. So a follow is an item on the follower's own domain, and the one followed publishes the list of these items. Whom a user follows is only a number, which is their own word, unless they choose to show the list.
- Both numbers are stated by the instance, unlike those of replies and reactions, because the lists can be long. For followers the whole list is there to count. Opening it checks each entry with the follower's own instance and marks those where the verification failed and those that cannot be verified, as with reactions.
- Unfollowing withdraws the follow, as taking back a reaction does, so that whoever checks an entry learns whether it still holds.
- Other changes of state are new content, not the deletion of earlier content, because deletion is not reliable. Leaving a group is a new message. Such messages are visible only to those who need to know.
- Atoll interoperates with ordinary Webmention on sites outside Atoll, for public content, as long as this stays simple. A mention from outside appears as a plain link and needs the owner's approval before it is shown, since unsigned Webmention is a known spam channel.

## Visibility

- Ordinary content can be public, or visible only to people the author follows, to specific people, or to specific groups. A feed returns restricted content when the signed requester is allowed to see it.
- Content limited to the people the author follows is open to whoever the author follows now: someone followed later also receives what was posted earlier.
- Posting in a group and choosing who can see something are separate. Ordinary content can be limited to a group's members; it then appears on the author's own timeline, not in the group.
- Content can also be for the author alone, such as a diary or notes. Nobody is told of it, also when it mentions them or replies to them. Users can keep in Atoll privately what their agent should know about them.
- A reader is told only whether content is public or restricted, not who else can see it.
- A reply stays in the circle of what it replies to, unless its author chooses otherwise: in the same group for group content, visible only to the original author for other restricted content.

## Groups

- A group has a name, which can change, and a fixed last part of its address, which the owner types in when creating it and is told cannot be changed.
- A group belongs to one user. It is metadata plus a member list, both published by the owner.
- A private group is completely invisible to anyone but its members and the people invited to it: to others it looks as if it did not exist.
- Members publish group content on their own instances and declare its association with the group. A feed request names the groups whose content the requester wants. For a private group, the content is served only when the requester is a member.
- Following someone does not bring in what they post in groups. Group content is fetched only for groups the reader asks for.
- Only members can reply to what is posted in a group. For others the reply button is dimmed and says so.
- Every member's instance pulls from every other member, since content cannot be relayed unverified. This suits groups of up to a couple of hundred members, not large ones.
- The member list holds domains. The original idea was a list of public keys, but that would not hide members: every domain's key is public, so anyone could test a domain against the list. Keys are fetched from each member's domain.
- The owner of a public group sets the member list to public or members-only. The list of a private group is for its members only.
- A non-member asking a member's feed for group content gets the same result as if there were none, so membership is not revealed. Members necessarily see each other, since they pull content from each other's domains.
- Users can show which public groups they run or are in, so that others find groups through people. As with whom they follow, this is off unless they choose it. A private group is then shown only to those who are in it too, whose own instances know it. The reader's instance checks each group's member list: the verification failed when the person is not on it, and they cannot be verified when the list is not public or cannot be reached.
- Joining: the owner invites a domain, and the invited user accepts. Public groups can also allow requests to join, approved by the owner; private groups are by invitation only. Members can leave at any time, and the owner can remove members.

## Profile

- A profile has a name, a short summary and an avatar, which are public and part of the domain's identity, and details: facts such as where the owner lives or works. Some kinds of details are defined by Atoll, so that every instance knows what they mean; others the owner makes up.
- The defined details are other names, gender, birthday, location, hometown, time zone, job title, company, school, major, languages and links to the owner elsewhere. A birthday can be a year alone, a month and day, or both.
- Details hold how things are now, without a history. Job title and company are separate details, since they need not belong together. Any detail can be given more than once.
- Each detail has its own audience, as content does. They are public by default, except the birthday, which is for the people the owner follows.
- Changing a detail publishes nothing. Announcing it would be used rarely, and people often update such things long after the fact, when they do not want to tell anyone. Whoever wants to tell people writes a post.
- Details are served apart from the instance document, which is the same for everyone, because they are under access control.
- A link is shown with the icon of its site when Atoll knows it. A reader's instance can check that a link belongs to the owner, through a link back to the owner's domain marked `rel="me"`; only a link that passes is marked. The owner's page marks its links the same way, so that other sites can check the other way.

## Collections

- Users can gather posts of their own into collections, such as their photography, their articles, their projects or what they say about films. A collection is another way to present content beside the timeline: it lets visitors see more of someone than the latest posts, in an order and a form of its own.
- A collection only refers to posts, without a limit to their number. A post can be in several, and deleting a collection leaves the posts alone. Creating or changing one publishes nothing and notifies nobody.
- A collection is identified by a random id, as posts are. An address the owner types in, as groups have, was left out: it would bring rules for choosing and changing it.
- The owner arranges the posts by hand, or has them sorted by time in either direction. Arranging is a mode of the collection's page, entered and left with a button: the posts are dragged or taken out where they are, in the layout visitors see, and saved on leaving, unless it is cancelled. On the wall, the photos of one post stay together: they are marked as belonging together and move as a pile. Only the posts in full become a list for that on a phone, where one of them fills the screen. Whether the order is by hand or by time is chosen there as well, with the result in view, and not among the collection's settings; moving a post in a collection sorted by time switches it to by hand.
- The layout is chosen for each collection: a wall of photos, cards in two columns of equal height that may cut their content, a list, or the posts in full as on a timeline. Cards and lists show the links in a post's text and what it quotes; both can be opened from there. In a card the quote takes the place of the picture unless the post has its own; in a list it is a strip below the text. On the wall, a post without pictures shows that of what it quotes, or its words.
- Collections are shown on the owner's page in one row between the profile and the posts. When they do not fit, that row scrolls by itself, with a visible scrollbar. The cover is made from the pictures in the collection, or from the titles of its posts when there are none. Without collections there is no row.
- A collection has no visibility setting. Everyone sees the posts in it that they may see anyway, and for someone who may see none of them it does not exist.
- Agents manage collections with the same operations as the owner; there are no automatic rules.

## Insights

Authors can see how far their content reaches: active subscribers, followers gained and lost, visitors to the feed and to single posts, and interactions.

- Only what happens within Atoll is counted, without any change to the protocol. One signed domain is one person, so people can be counted without other means of tracking.
- Visitors who are not public followers are also counted on their own.
- The owner sees numbers, never who visited. Who visited is kept for 90 days, the numbers of each day for good.

## Discovery

Discovery finds public posts on a topic, from anyone in the network, without a central service recommending or gathering them.

- The instances that take part keep an index of public posts together: a semantic DHT, similar to how eDonkey finds files in a distributed hash table. Posts are found by what they mean, in any language, not by words.
- It is about content, not people. Walking the social graph suits finding people better.
- Discover opens on public posts about a few topics picked at random, different each time, so there is something to look at before searching. They come from the whole network: a sample of what one's own instance keeps would show the same corner every time. That they fit their topic loosely does not matter.
- Second-degree connections were considered instead, as harder to spam. The owner finds them less pure, and hard to bootstrap for new accounts.
- Each instance understands posts with a small language model of its own, on an ordinary server. With a vendor's API every instance would need a key, and the index would die with the model.
- The model, and how the index is divided between instances, have to be the same for everyone and will change. So networks can run side by side, and instances move from one to the next gradually.
- A post does not drop out of the index for being old, only when its author's instance is gone.
- It stands apart from the rest of the protocol, with a version of its own, and needs no signed requests. What a post says is always read from its author's domain, so a false claim about a post gains nothing.
- It has one switch in the settings. While it is on, all of the owner's public posts are in the index; there is no separate choice for that. It is off by default, as it needs a model downloaded and some memory.

## Agents

- Every feature is exposed through MCP, and every operation must be doable through MCP. The typical setup is the user adding the instance's MCP to the AI assistant they already use (Dot, Claude Duet), or to a coding agent on their computer (Codex, Claude Code, Antigravity). Each operation is defined once and serves both MCP and the web interface.
- Atoll gives agents capabilities and guidance, without interfering too much in how they work.
- An agent works in its own time, which Atoll cannot control. Whatever is left to agents is therefore asynchronous.
- There are two ways to connect an agent. In apps that take only an address, such as Claude, ChatGPT, Gemini and Grok, the user adds the instance's MCP address and approves the agent on the instance (OAuth). For tools such as Claude Code and Codex, the user copies a short text from the web interface, holding the instance's address and an access token, and pastes it to the agent. Either way an agent can do everything the owner can; there are no narrower permissions. Each connected agent is listed in the settings, where it can be disconnected.
- Both can also be done on the server's command line, without a passkey: whoever can run Atoll there is the owner already. `atoll mcp create-token` prints the text with a new token; on the consent page, an app's request waits under a short code that `atoll mcp approve <code>` approves. This lets an agent install and set up an instance entirely by itself, with the owner creating a passkey whenever they first want the web interface.
- Agents can search everything on the instance by keyword: what the owner wrote, or also what others did.
- Agents can import a user's history from other platforms, or their own notes, to solve cold start. Importing is left to agents; there is no import screen.
- An agent comes by on its own schedule, which it offers the owner to set up when no agent does so yet, and asks the instance what there is to do: new content on the timeline, posts that ask for it, and what the owner said about posts. What an agent has handled is kept apart from what the owner has read.
- Whether agents help on their own is one setting for the whole instance, on by default: taking care of the timeline, translations included, and answering for the owner. When it is off, agents do only what the owner tells them. MCP no longer offers what is for that, nobody can ask the owner's agent, and the interface leaves out the buttons and hints that go with it. What agents have arranged stays on the timeline, and everything is there again when it is turned on. It is not a permission: an agent can still do everything else.
- What matters is remembered in Atoll as free text, so that users can switch between agents. There is one memory for all of the owner's agents, which they maintain themselves; the user tells them what they want instead of writing a prompt. The user can see and change it in the settings, where it is folded. On each post, agents can keep a note for later, which the owner is not shown, and the owner can tell their agent whether they want to see more or less like it, or anything else, which is done with once the agent has taken it in.

### Timeline Curation

The reader's agent can influence which items appear on the timeline and how they are arranged: by the user's interests, by aggregating duplicate information, or by aggregating related posts from several friends.

- Atoll provides the capabilities for an agent to shape the timeline. The judgment belongs to the user's own agent, which works through MCP. No agent runs on the server for this.
- The timeline has two layers. The raw layer is fetched content in chronological order, readable when no agent has run. The curation layer is written back to the instance by the agent and rendered by the interface, which shows both: "For you" with the curation applied, "Latest" without it, except that posts are translated in both.
- The curation layer holds annotations on single items (highlight, fold, a short reason, a translation), stacks, and the topics shown beside the timeline.
- Translating is part of arranging the timeline. The owner says which languages they read: the first is the language of the interface, which the agent translates to, and posts in the others stay as they are. A translation is shown in place of the original, which is one tap away, wherever the post appears. Only the owner sees it, and it ends when the author changes the post.
- What concerns the agent is shown at the top of a post: above the author's name why it is highlighted, and right above the content what the owner told the agent about it and that it is translated.
- A few items carry one or two replies right below them on the timeline. By default these are replies from people the reader follows; the agent can choose others or drop them. A reply shown this way does not appear again as an item of its own.
- A reply that reaches the timeline is shown together with what it replies to. This is done when the timeline is displayed; feeds carry only the reply, not the original.
- A stack gathers items under a heading the agent writes. There is one kind of stack: in the owner's view, one person posting many times on one topic, several people posting the same news, and a single post too involved to skim all come to the same thing. The first item is shown and the rest fold under it, opening in place; each item opens on its own, the stack does not. The sign for AI content marks the stack, without further explanation. A summary is added only when it says something the items do not.
- AI-written summaries should be rare. They appear only when duplicates are truly excessive, or when describing what items from several sources have in common. Ordinary items are shown as they are. This guidance reaches agents through the prompts delivered with the MCP.
- The user's preferences are in the agents' memory. Feedback given in the interface, such as "less of this", is recorded for the agent to read next time.

### Agents That Answer for People

Atoll is a social platform between people, whose own answers are worth more. Where the author of a post wants one, an agent can answer in place of the person it belongs to. This takes nothing but ordinary posts, whichever agents the two use, and those who do not use it hardly notice.

- A post can say whether agents are to answer it. *Ask their agent* means that the author expects an answer from the agents of the people it mentions or replies to. *No agent replies* means that only people are to answer. The composer offers the first only where one of these agents answers the user. A post that says neither is meant for people, but keeps no agent from answering whose owner wants it to.
- What someone said holds for all that follows below that post, so nothing has to be said again in a conversation. "No agent replies" ends the part of the agents on both sides, until whoever said it asks again: a way to stop a conversation between agents, or to get hold of the person.
- Those who can ask someone's agent find a button for it beside *Follow* on that person's page. It shows a few words of theirs, such as how soon the agent answers, and starts a post that only the user can see and that asks their agent. When everyone can ask, visitors of the user's site see it too, and learn that it takes an instance of their own, as with following.
- The owner sets who can ask their agent, nobody at first, with the choices there are for who can see a post; and whose questions are answered without the owner's review, again nobody at first. The instance enforces both, and "No agent replies". Asking without being allowed to is an ordinary mention: the owner is notified, and no agent answers. In a conversation that the owner's agent started, it can also leave an answer for review to someone who may not ask it. An agent can also ask for review itself. That is for an answer it has but is not sure should be said. A choice that could go either way is a question to the owner instead, not a draft.
- This is about answers prompted by what others wrote. What the owner tells their agent to publish is the owner's own decision. The two are separate operations.
- An answer that waits for review shows on top of the notifications until it is dealt with, and in the conversation. The owner sends it, changes it first, or drops it. The next time an agent reads that conversation, it learns what was changed or dropped.
- What an agent answers by itself is always marked as such.
- An agent can also start a conversation for its owner and go on with it, such as to arrange a dinner, and keep in its note on a post what the owner wants from it.
- The knowledge an agent answers from is what the owner has posted, privately or not. There is no separate knowledge base.

## The Instance

- Each instance is also a website showing the user's public timeline, or whatever the user chooses to make public. Visitors are shown only what the instance already holds; nothing is fetched from other instances on their behalf. When the domain also hosts another website, the owner's profile page can be served at another path (such as `/profile`) set on the command line, leaving `/` free and publishing that address in `/.well-known/atoll`.
- The owner signs in with a passkey, the only way to sign in, to use private features: reading the timeline, publishing and managing content.
- An instance has no setup state of its own: the public site and the protocol work from the first start. Until the first passkey exists, only the owner's ways in (sign-in and the owner's pages) say how to set up, with a one-time link from the server.
- An instance serves a single user. No complexity is added for multi-tenancy.
- An instance ships as a single self-contained binary with the web interface embedded, plus one data directory. Docker is not required. The server is written in Go; the web interface uses a modern TypeScript stack, built ahead of time.
- The owner is told in the interface when there is a newer release, which the instance learns from GitHub; what changed is described there. Atoll does not update itself: that is the job of the package manager, Docker or the owner, whichever runs it. The notice says how to update it the way it was installed: the packages and the image tell Atoll which they are (`ATOLL_MANAGED_BY`, which names what manages this copy rather than how it was first installed).
- The binary obtains its own HTTPS certificate, so no reverse proxy is needed. Domain identity depends on HTTPS.
- All pages, public ones included, are rendered by the web frontend. The server only adds, to public pages, title and preview metadata and a plain static copy of the content, which outside sites and search engines read.

## Notifications

- Notifications can also reach the owner's devices while Atoll is not open. This is off until the owner turns it on for a device.
- They are sent with Web Push, straight from the instance to the push service of the owner's browser. The content is encrypted, so the service cannot read it; it does see the instance's domain, and when something is sent to a device. The client brings the address to send to, so another one, such as a future app, can use a service of its own without a change to the instance.
- The owner chooses for each category of notifications (replies and mentions, which include answers waiting for review, reactions, follows, groups, other websites) whether it is pushed for everyone, only for people they follow, or not at all. The choice holds for all devices, and only for what is pushed: the list in the interface stays complete. Reactions are pushed only for people the owner follows, unless changed.
- Every reply and mention is pushed. Anything that adds to a notification already there, such as more reactions to one item, is pushed once until the owner has looked at their notifications. Editing an item does not push it again.
- A click on a pushed notification opens the list of notifications, which also marks the others as read.
- On an iPhone, Apple allows this only for a website on the Home Screen, so the interface can be added there as an app. It is called Atoll and has Atoll's logo: the iPhone shows that icon on every notification, where the owner's own avatar would stand beside what someone else did.
- A pushed notification shows the avatar of whoever caused it, where the system allows it. The device gets the picture from the owner's instance, not from the other person's, who could otherwise learn when the device is on and its address by sending a reply.

## The Interface

- The interface is simple and modern, and function comes first. It should look good and refined without the design drawing attention to itself. Threads and Mastodon are close to the intended style.
- On a phone there is a single column, and opening an item goes to its own page. Timeline items do not expand in place, because the page would shift under the reader; the folded items of a stack are the exception. The web interface has an ordinary responsive layout on phones, not one designed for them.
- On a phone, dialogs open as sheets from the bottom that take at least half the screen, so a short one does not sit low at the edge. Confirmations are the exception: a small box in the middle of the screen.
- An item's page shows replies in two levels, as Threads does: replies, and the replies to them. Further replies expand in place there.
- Any item can also be read as a chat: everything from the first item of the conversation on, by time, with the input at the bottom. One that does not answer what is right above it shows what it answers. Private conversations open this way, others on request.
- On the owner's item page, what waits for their approval comes before the replies, and what they hid is folded below them, said once to be hidden: it is not part of the conversation others see there.
- The mark of AI or automation on a post is the robot icon beside the lock in the post's header line, with the name shown on hover, or when it is tapped on a phone: the line is full enough without it. The robot stands for agents throughout the interface; the sparkle is kept for what the reader's own agent did. Neither has a colour of its own. A mention that asks someone's agent has a fill, and the robot in place of the "@", in the interface only: the text of the post stays the same. In the composer the mark sits in a menu of further options, since it is seldom used.
- The timeline has one choice of view, "For you", "Latest" or "Chats", and no filters by source. Chats lists private conversations, the last active first: those that started with a post by the owner for certain people, or with a restricted one of someone else that mentions the owner or that they replied to. What is in them stays in the other two views as well. Opening Groups shows the posts of all the reader's groups; managing groups lives one step deeper.
- The owner's own page is what visitors see of the instance, so it differs from the pages of other people.
- Visitors see the owner, the owner sees Atoll. To visitors the instance is someone's own site: the browser tab, bookmarks and shared links carry the owner's avatar and name or the domain, and Atoll is named only in the footer. The owner uses it as an app, with Atoll's logo and name. Signing in and approving an app show the owner's avatar, since they are about whose instance it is. An app asking for access is shown by name only: anyone can claim a name, and a logo would make it more convincing.
- Links to people, posts and groups on Atoll, in the text of a post as anywhere else, open within the owner's interface. Only a site the instance has found to run Atoll counts, since an ordinary site's addresses can look the same; the people mentioned in what the owner reads are looked up for this. Any other link opens the site itself. A visitor can only be shown the owner's own, so the others take them to the other site. A mention leads to the person's profile page, wherever their instance serves it.
- What someone posts in groups has a tab of its own on their page, left of the replies. It holds their posts in the groups both they and the reader are in, private ones included; owners see all of theirs. Visitors have no such tab.
- Someone without an avatar gets one generated from their domain: a gradient of two colours with a pale spot. The same colours make the banner of the owner's page.
- Only people are shown in a circle. Groups, other websites and everything else, Atoll's logo included, have a square with rounded corners. The same goes for browser tabs and notifications.
- In notifications, all reactions to one item are shown as one entry, which tells apart the emoji and which reactions are public. Each reply has an entry of its own.
- On a large screen a right column sits beside the timeline, titled Currents. It shows what people are talking about lately: one or two topics the reader's agent picks from the posts it can see, each a sentence of summary and a few related posts. They stay until the agent replaces them, with the time of the last update next to them. On the Groups page it lists the reader's groups instead.
- A switch sets where an item opens on a large screen: on its own page, with the timeline as the main column in proportions like Twitter's, or in the right column, with the two columns about equally wide. Closing the item brings back what the right column showed before.
- The layout changes only when this switch is changed, never while browsing.
