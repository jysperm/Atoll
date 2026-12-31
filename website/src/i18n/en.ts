// What the site says outside the docs, which are files of their own. The other
// languages say the same in their own way rather than follow the English word
// for word. [text](address) is a link.
export const en = {
  tagline: 'Atoll, a social network with no one in the middle',
  description: 'A social network where everyone runs their own instance, under their own domain name.',
  nav: { site: 'Site', docs: 'Docs', faq: 'FAQ', community: 'Community', updates: 'Updates', language: 'Language' },
  footer: {
    since: 'Atoll since 2026',
    links: 'Open source on [GitHub]({repo}). Follow [@atoll.land]({account}) for updates.',
  },
  docs: {
    pages: 'Documentation',
    onThisPage: 'On this page',
    gettingStarted: 'Getting started',
    howItWorks: 'How Atoll works',
    protocol: 'Protocol specification',
    discovery: 'Discovery protocol',
    api: 'Client API',
    // A way to install Atoll, beside the names of the others.
    binary: 'Binary',
  },
  notFound: {
    title: 'Page not found',
    heading: 'There’s nothing at this address',
    text: '[Go to the front page](/) or [read the docs](/docs/getting-started).',
  },
  community: {
    title: 'Community',
    description: 'People who run their own Atoll instance.',
    heading: 'Who’s on Atoll',
    lead: 'There is no central list of who is on Atoll, so this is a list of people who asked to be on it. Everything shown here comes from their own instances.',
    kinds: { people: 'People', products: 'Products', bots: 'Bots' },
    join: 'Running Atoll yourself? [Suggest your domain on GitHub]({repo}/edit/main/website/src/people.json).',
  },
  home: {
    heading: 'A social network with no one in the middle',
    lead: 'Everyone runs their own instance of Atoll, and their domain name is their account. Your posts live on yours, your friends’ posts live on theirs, and the instances talk to each other directly.',
    setUp: 'Set up your own',
    demo: 'See a demo',
    demoAddress: 'https://alice.atoll.land/',
    timelineShot: 'Alice’s timeline in Atoll, with posts by Mei and Carol, a reply and a picture of a waxwing',
    threadShot: 'A post by Alice with a picture of geese at dusk, reactions and a reply, as Mei sees it',

    ownHeading: 'Your account should belong to you',
    ownText:
      'On most social networks, the company keeps your posts, your name and the list of people who follow you. It can change the rules, rearrange what you see or close your account. Decentralized networks spread that power out. Atoll spreads it all the way, to one person per instance.',

    postsHeading: 'Every post stays with its author',
    postsText:
      'Every post and reply is kept on its author’s own instance, where they can edit or delete it at any time. Your instance reads the feeds of the people you follow from their domains, fetches replies from whoever wrote them, and puts it all together as your timeline.',
    postsMore: '[Read how Atoll works](/docs/how-it-works)',

    discoveryHeading: 'Find posts beyond the people you follow',
    discoveryText:
      'Discover public posts by what they mean, in any language. No central service runs the search: instances keep the index together in a distributed hash table, and a local model on each reads the posts.',
    discoveryMore: '[Read how discovery works](/docs/how-it-works#discovery)',

    featuresHeading: 'Still a social network',
    featuresText: 'A timeline, replies, reactions, groups and private posts all work the way you expect, without a central service behind them.',
    audienceShot: 'Choosing who can see a post: everyone, people I follow, specific people or a group’s members',
    audienceHeading: 'Write for everyone, or for two people',
    audienceText: 'Post a quick note, a long article, photos, video or audio, and choose who can see each one.',
    groupsShot: 'Posts from two groups, Saturday Walk and Bread Club',
    groupsHeading: 'Groups that need no server of their own',
    groupsText: 'Whoever starts a group keeps the member list, and everyone posts from their own instance. To anyone outside, a private group looks as if it didn’t exist.',
    reactionsShot: 'A post with a public reaction by Carol, and a private one with the options to make it public or remove it',
    reactionsHeading: 'Say what you think in one emoji',
    reactionsText:
      'Agree, disagree, laugh or worry about it. Only the author sees your reaction, unless you make it public. Then the post also reaches the people who follow you.',
    siteShot: 'Alice’s public page with her picture, description and posts',
    siteHeading: 'It’s your website, too',
    siteText: 'Anyone can read your public posts at your domain, or follow them in a feed reader. [See a demo page](https://alice.atoll.land/)',

    runHeading: 'One program, one folder',
    runText:
      'Atoll is a single binary that runs on a small server. The web interface and the database are built in, and everything it stores is in one folder that you can copy, back up or take elsewhere.',
    agentText:
      'If you use an AI assistant, you can connect it over MCP, and it can do what you can do in the interface: publish, tidy your timeline or bring in old posts. It can also translate posts for you. Atoll works just as well without one.',
    faq: 'Read the FAQ',
  },
  // The three ways to arrange a social network.
  networks: [
    { title: 'One company', text: 'X, Instagram, Facebook. Everyone is on the company’s servers, and the company decides for all of them.' },
    {
      title: 'Many shared servers',
      text: 'Mastodon. You pick a server, and its administrators look after your account. If you move to another one, your posts stay behind.',
    },
    { title: 'Your own instance', text: 'Atoll. You run it yourself. Nobody else controls your account, so nobody else can suspend it.' },
  ],
  // The people in the drawings. Alice lives in Edinburgh, by the Firth of Forth.
  feeds: {
    title: 'Timeline',
    hours: (n: number) => `${n}h`,
    alice: 'Twenty geese went over the Firth while I looked for my gloves.',
    bob: 'Heard them over the bakery too.',
    mei: 'A night heron among the old lotus stems. It did not move.',
  },
  // What is searched for in the drawing, with room for about 16 letters.
  query: 'birds in winter',
  exchange: {
    post: 'Dusk over the Firth. Twenty geese went over…',
    reply: 'Heard them over the bakery too.',
    posts: 'Alice posts',
    postsText: 'The post is saved on her instance. That copy is the one that counts, and she can edit or delete it at any time.',
    asks: 'Bob’s instance asks for news',
    asksText: 'Bob follows Alice, so his instance checks hers every few minutes, the way a podcast app looks for new episodes.',
    asksNote: 'Anything new? It’s bob.example.',
    answers: 'Alice’s instance answers',
    answersText: 'It hands over what Bob is allowed to see. If a post isn’t meant for him, the answer doesn’t mention it.',
    answersNote: 'One new post.',
    replies: 'Bob replies',
    repliesText: 'The reply belongs to Bob, so it’s saved on his instance. His instance tells Alice’s, which then shows it under her post.',
    repliesNote: 'Bob replied to your post.',
  },
}

export type Messages = typeof en
