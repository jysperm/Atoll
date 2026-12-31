import type { Messages } from './en'

// A space goes between Chinese and Latin text and around links. Quotes are 「」.
export const zh: Messages = {
  tagline: 'Atoll，去中心化的社交网络',
  description: '去中心化的社交网络，每个人都用自己的域名运行自己的实例。',
  nav: { site: '网站', docs: '文档', faq: '常见问题', community: '社区', updates: '动态', language: '语言' },
  footer: {
    since: 'Atoll since 2026',
    links: '开源于 [GitHub]({repo}) · 关注 [@atoll.land]({account}) 获取最新动态',
  },
  docs: {
    pages: '文档',
    onThisPage: '目录',
    gettingStarted: '快速开始',
    howItWorks: '工作原理',
    protocol: '协议规范',
    discovery: '内容发现协议',
    api: '客户端 API',
    binary: '二进制文件',
  },
  notFound: {
    title: '页面不存在',
    heading: '页面不存在',
    text: '[返回首页](/) 或 [查看文档](/docs/getting-started)',
  },
  community: {
    title: '社区',
    description: '正在使用 Atoll 的人。',
    heading: '谁在使用 Atoll',
    lead: 'Atoll 没有全局用户目录，这里的人都是自愿被列出的，展示的信息来自他们各自的实例。',
    kinds: { people: '个人', products: '产品', bots: '机器人' },
    join: '你也在使用 Atoll？[在 GitHub 上提交你的域名]({repo}/edit/main/website/src/people.json)。',
  },
  home: {
    heading: '不依赖平台的社交网络',
    lead: '在 Atoll，每个人都有自己的实例，域名就是账号。你的帖子保存在你的实例上，朋友的帖子保存在朋友的实例上，实例之间直接通信。',
    setUp: '部署自己的实例',
    demo: '查看示例',
    demoAddress: 'https://xiaoming.atoll.land/',
    timelineShot: 'Alice 的时间线，其中有 Mei 和 Carol 的帖子、一条回复和一张太平鸟的照片',
    threadShot: 'Mei 看到的 Alice 的帖子，附有一张黄昏雁群的照片，下方是表情回应和一条回复',

    ownHeading: '账号应该属于你自己',
    ownText:
      '在大多数社交网络上，你的帖子、名字和关注者名单都由一家公司管理。这家公司可以修改规则、调整你看到的内容，也可以封禁你的账号。去中心化网络分散了这种权力，Atoll 则更加彻底：每个人都有自己的实例。',

    postsHeading: '内容由作者自己保管',
    postsText:
      '帖子和回复都保存在作者自己的实例上，作者可以随时编辑或删除。你的实例会从你关注的人那里拉取新帖子，从回复者那里拉取回复，汇总成你的时间线。',
    postsMore: '[了解工作原理](/docs/how-it-works)',

    discoveryHeading: '发现关注之外的内容',
    discoveryText:
      '按语义搜索公开帖子，不受语言限制。搜索不依赖中心服务，索引由各个实例通过分布式哈希表共同维护，帖子的内容由每个实例上的本地模型来理解。',
    discoveryMore: '[了解内容发现的原理](/docs/how-it-works#discovery)',

    featuresHeading: '该有的社交功能都有',
    featuresText: '时间线、回复、表情回应、群组和私密帖子，用起来都和你习惯的一样，只是不再依赖中心服务。',
    audienceShot: '选择帖子的可见范围：所有人、我关注的人、指定的人或群组成员',
    audienceHeading: '自己决定谁能看到',
    audienceText: '短文、长文、图片、视频、音频都可以发布，每条帖子都能单独设置可见范围。',
    groupsShot: '来自「周六散步」和「面包俱乐部」两个群组的帖子',
    groupsHeading: '群组也不需要中心服务器',
    groupsText: '成员名单保存在群主的实例上，成员在各自的实例上发帖。私密群组对外完全不可见。',
    reactionsShot: '一条帖子，有 Carol 公开的表情回应，还有一个非公开的表情回应，可以选择公开或移除',
    reactionsHeading: '用表情表达想法',
    reactionsText: '赞同、反对、好笑、担忧，都可以用一个表情来回应。默认只有作者能看到，你也可以选择公开，把这条帖子同时分享给你的关注者。',
    siteShot: 'Alice 的公开主页，有头像、简介和帖子',
    siteHeading: '同时也是你的网站',
    siteText: '任何人都可以通过你的域名查看公开帖子，也可以用 RSS 阅读器订阅。[查看示例主页](https://xiaoming.atoll.land/)',

    runHeading: '单个程序，单个目录',
    runText: 'Atoll 是单个二进制文件，在小型服务器上就能运行，内置了网页界面和数据库。所有数据都在一个目录里，方便复制、备份和迁移。',
    agentText:
      '如果你使用 AI 助手，可以通过 MCP 接入。你在界面上能做的事它都能做，例如发帖、整理时间线、导入以前的帖子，还可以帮你翻译外语帖子。不使用 AI 也不影响任何功能。',
    faq: '查看常见问题',
  },
  networks: [
    { title: '一家公司', text: 'X、Instagram、Facebook。所有人都在同一家公司的服务器上，规则由公司决定。' },
    { title: '多个公共服务器', text: 'Mastodon。选择一台服务器注册，账号由服务器的管理员管理。更换服务器时，以前的帖子无法带走。' },
    { title: '每人一个实例', text: 'Atoll。实例由你自己运行，账号不受其他人控制，也没有人能封禁。' },
  ],
  feeds: {
    title: '时间线',
    hours: (n) => `${n} 小时前`,
    alice: '找手套的时候，二十只大雁从海湾上空飞了过去。',
    bob: '我在面包店也听到了。',
    mei: '枯荷丛里有一只夜鹭，一动不动。',
  },
  query: '冬天里的鸟',
  exchange: {
    post: '海湾的黄昏，二十只大雁飞过……',
    reply: '我在面包店也听到了。',
    posts: 'Alice 发布帖子',
    postsText: '帖子保存在 Alice 自己的实例上，可以随时编辑或删除，其他地方的副本都以这里为准。',
    asks: 'Bob 的实例检查更新',
    asksText: 'Bob 关注了 Alice，所以他的实例每隔几分钟就会检查一次 Alice 有没有新帖子，和播客应用检查新节目一样。',
    asksNote: '我是 bob.example，有新帖子吗？',
    answers: 'Alice 的实例返回新帖子',
    answersText: '只会返回 Bob 有权限查看的帖子，结果中也不会提到其他帖子的存在。',
    answersNote: '有一条新帖子。',
    replies: 'Bob 发布回复',
    repliesText: '回复保存在 Bob 自己的实例上，同时会通知 Alice 的实例，显示在 Alice 的帖子下面。',
    repliesNote: 'Bob 回复了你的帖子。',
  },
}
