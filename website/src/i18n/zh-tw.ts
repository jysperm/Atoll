import type { Messages } from './en'

// Written for Taiwan, not converted from zh.ts. A space goes between Chinese
// and Latin text and around links. Quotes are 「」.
export const zhTW: Messages = {
  tagline: 'Atoll，去中心化的社群網路',
  description: '去中心化的社群網路，每個人都用自己的網域架設自己的實例。',
  nav: { site: '網站', docs: '文件', faq: '常見問題', community: '社群', updates: '動態', language: '語言' },
  footer: {
    since: 'Atoll since 2026',
    links: '開源於 [GitHub]({repo}) · 追蹤 [@atoll.land]({account}) 取得最新消息',
  },
  docs: {
    pages: '文件',
    onThisPage: '目錄',
    gettingStarted: '快速入門',
    howItWorks: '運作原理',
    protocol: '協定規格',
    discovery: '內容探索協定',
    api: '用戶端 API',
    binary: '執行檔',
  },
  notFound: {
    title: '找不到頁面',
    heading: '找不到這個頁面',
    text: '[回到首頁](/) 或 [閱讀文件](/docs/getting-started)',
  },
  community: {
    title: '社群',
    description: '正在使用 Atoll 的人。',
    heading: '誰在使用 Atoll',
    lead: 'Atoll 沒有全域的使用者名錄，這裡的人都是自願列出的，顯示的資訊來自他們各自的實例。',
    kinds: { people: '個人', products: '產品', bots: '機器人' },
    join: '你也在使用 Atoll 嗎？[在 GitHub 上提交你的網域]({repo}/edit/main/website/src/people.json)。',
  },
  home: {
    heading: '不依賴平台的社群網路',
    lead: '在 Atoll，每個人都有自己的實例，網域就是帳號。你的貼文存放在你的實例上，朋友的貼文存放在朋友的實例上，實例之間直接溝通。',
    setUp: '架設自己的實例',
    demo: '查看示範',
    demoAddress: 'https://alice.atoll.land/',
    timelineShot: 'Alice 的時間軸，其中有 Mei 和 Carol 的貼文、一則回覆和一張黃連雀的相片',
    threadShot: 'Mei 看到的 Alice 的貼文，附有一張黃昏雁群的相片，下方是表情回應和一則回覆',

    ownHeading: '帳號應該屬於你自己',
    ownText:
      '在大多數社群網路上，你的貼文、名稱和追蹤者名單都由一家公司管理。這家公司可以修改規則、調整你看到的內容，也可以停用你的帳號。去中心化網路分散了這種權力，Atoll 則更加徹底：每個人都有自己的實例。',

    postsHeading: '內容由作者自己保管',
    postsText:
      '貼文和回覆都存放在作者自己的實例上，作者隨時可以編輯或刪除。你的實例會從你追蹤的人那裡擷取新貼文，從回覆者那裡擷取回覆，彙整成你的時間軸。',
    postsMore: '[了解運作原理](/docs/how-it-works)',

    discoveryHeading: '探索追蹤以外的內容',
    discoveryText:
      '依語意搜尋公開貼文，不受語言限制。搜尋不依賴中央服務，索引由各個實例透過分散式雜湊表共同維護，貼文的內容則由每個實例上的本地模型來理解。',
    discoveryMore: '[了解內容探索的原理](/docs/how-it-works#discovery)',

    featuresHeading: '該有的社群功能都有',
    featuresText: '時間軸、回覆、表情回應、群組和私密貼文，用起來都和你習慣的一樣，只是不再依賴中央服務。',
    audienceShot: '選擇貼文的可見範圍：所有人、我追蹤的人、指定的人或群組成員',
    audienceHeading: '自己決定誰看得到',
    audienceText: '短文、長文、相片、影片、音訊都能發佈，每則貼文都能個別設定誰可以看。',
    groupsShot: '來自「週六散步」和「麵包社」兩個群組的貼文',
    groupsHeading: '群組也不需要中央伺服器',
    groupsText: '成員名單存放在群組管理員的實例上，成員在各自的實例上發文。外界完全看不到私密群組的存在。',
    reactionsShot: '一則貼文，有 Carol 公開的表情回應，還有一個非公開的表情回應，可以選擇公開或移除',
    reactionsHeading: '用表情表達想法',
    reactionsText: '贊同、反對、好笑、擔心，都可以用一個表情來回應。預設只有作者看得到，你也可以選擇公開，把這則貼文一併分享給你的追蹤者。',
    siteShot: 'Alice 的公開個人頁面，有大頭貼、簡介和貼文',
    siteHeading: '同時也是你的網站',
    siteText: '任何人都可以透過你的網域瀏覽公開貼文，也可以用 RSS 閱讀器訂閱。[查看示範頁面](https://alice.atoll.land/)',

    runHeading: '一個程式，一個資料夾',
    runText: 'Atoll 是單一執行檔，小型伺服器就能執行，內建網頁介面和資料庫。所有資料都在一個資料夾裡，方便複製、備份和搬移。',
    agentText:
      '如果你使用 AI 助理，可以透過 MCP 連接。你在介面上能做的事它都能做，例如發文、整理時間軸、匯入以前的貼文，還可以幫你翻譯外語貼文。不使用 AI 也不影響任何功能。',
    faq: '查看常見問題',
  },
  networks: [
    { title: '一家公司', text: 'X、Instagram、Facebook。所有人都在同一家公司的伺服器上，規則由公司決定。' },
    { title: '許多共用伺服器', text: 'Mastodon。選擇一台伺服器註冊，帳號由伺服器的管理員管理。換到別台伺服器時，以前的貼文帶不走。' },
    { title: '每人一個實例', text: 'Atoll。實例由你自己架設，帳號不受其他人控制，也沒有人能停權。' },
  ],
  feeds: {
    title: '時間軸',
    hours: (n) => `${n} 小時前`,
    alice: '找手套的時候，二十隻雁從海灣上空飛過。',
    bob: '我在麵包店也聽到了。',
    mei: '枯荷叢裡有一隻夜鷺，一動也不動。',
  },
  query: '冬天裡的鳥',
  exchange: {
    post: '海灣的黃昏，二十隻雁飛過……',
    reply: '我在麵包店也聽到了。',
    posts: 'Alice 發佈貼文',
    postsText: '貼文存放在 Alice 自己的實例上，隨時可以編輯或刪除，其他地方的副本都以這裡為準。',
    asks: 'Bob 的實例檢查更新',
    asksText: 'Bob 追蹤了 Alice，所以他的實例每隔幾分鐘就會檢查 Alice 有沒有新貼文，就像 Podcast App 檢查新單集一樣。',
    asksNote: '我是 bob.example，有新貼文嗎？',
    answers: 'Alice 的實例回傳新貼文',
    answersText: '只會回傳 Bob 有權限查看的貼文，也不會提到其他貼文的存在。',
    answersNote: '有一則新貼文。',
    replies: 'Bob 發佈回覆',
    repliesText: '回覆存放在 Bob 自己的實例上，同時會通知 Alice 的實例，顯示在 Alice 的貼文下方。',
    repliesNote: 'Bob 回覆了你的貼文。',
  },
}
