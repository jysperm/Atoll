import type { Messages } from './en'

export const ja: Messages = {
  tagline: 'Atoll — 分散型SNS',
  description: '一人ひとりが自分のドメインで自分のインスタンスを動かす、分散型のSNSです。',
  nav: { site: 'サイト', docs: 'ドキュメント', faq: 'FAQ', community: 'コミュニティ', updates: 'お知らせ', language: '言語' },
  footer: {
    since: 'Atoll since 2026',
    links: 'オープンソースとして[GitHub]({repo})で公開しています。最新情報は[@atoll.land]({account})をご覧ください。',
  },
  docs: {
    pages: 'ドキュメント',
    onThisPage: '目次',
    gettingStarted: 'はじめに',
    howItWorks: 'Atollのしくみ',
    protocol: 'プロトコル仕様',
    discovery: '「発見」のプロトコル',
    api: 'クライアントAPI',
    binary: 'バイナリ',
  },
  notFound: {
    title: 'ページが見つかりません',
    heading: 'ページが見つかりません',
    text: '[トップページ](/)または[ドキュメント](/docs/getting-started)をご覧ください。',
  },
  community: {
    title: 'コミュニティ',
    description: 'Atollを使っている人たち。',
    heading: 'Atollを使っている人たち',
    lead: 'Atollには全ユーザーの一覧がないため、掲載を希望した人を紹介しています。表示内容は、それぞれのインスタンスから取得したものです。',
    kinds: { people: '個人', products: 'プロダクト', bots: 'ボット' },
    join: 'Atollをお使いですか？[GitHubでドメインの掲載を申請]({repo}/edit/main/website/src/people.json)できます。',
  },
  home: {
    heading: 'プラットフォームに頼らないSNS',
    lead: '一人ひとりが自分のAtollインスタンスを持ち、ドメイン名がそのままアカウントになります。あなたの投稿はあなたのインスタンスに、友だちの投稿は友だちのインスタンスに保存され、インスタンス同士が直接通信します。',
    setUp: '自分のインスタンスを作る',
    demo: 'デモを見る',
    demoAddress: 'https://alice.atoll.land/',
    timelineShot: 'AtollでのAliceのタイムライン。MeiとCarolの投稿、返信、レンジャクの写真が並んでいる',
    threadShot: 'Meiから見たAliceの投稿。夕暮れのガンの写真に、リアクションと返信が付いている',

    ownHeading: '自分のアカウントは自分で管理',
    ownText:
      '多くのSNSでは、投稿も名前もフォロワーの一覧も、1つの会社が管理しています。会社の判断でルールや表示内容が変わったり、アカウントを凍結されたりすることもあります。分散型SNSはこうした権限を分散させるしくみです。Atollはそれを徹底し、1人に1つのインスタンスとしました。',

    postsHeading: '投稿は書いた人が管理',
    postsText:
      '投稿も返信も書いた人のインスタンスに保存され、いつでも編集や削除ができます。あなたのインスタンスは、フォロー中の人の投稿とそれに付いた返信を、それぞれのインスタンスから取得して、1つのタイムラインにまとめます。',
    postsMore: '[Atollのしくみを見る](/docs/how-it-works)',

    discoveryHeading: 'フォロー外の投稿も見つかる',
    discoveryText:
      '公開投稿を、言語を問わず意味で検索できます。検索に中央のサービスは使いません。インスタンス同士が分散ハッシュテーブルで索引を共同管理し、投稿の内容は各インスタンスのローカルモデルが読み取ります。',
    discoveryMore: '[「発見」のしくみを見る](/docs/how-it-works#discovery)',

    featuresHeading: 'SNSの機能もひと通り',
    featuresText: 'タイムライン、返信、リアクション、グループ、限定公開の投稿を、いつものSNSと同じ感覚で使えます。中央のサービスは必要ありません。',
    audienceShot: '投稿の公開範囲を選ぶ画面。全員、フォロー中の人、特定の人、グループのメンバーから選べる',
    audienceHeading: '公開範囲は投稿ごとに',
    audienceText: '短い投稿、長い記事、写真、動画、音声に対応し、誰に見せるかを1件ずつ選べます。',
    groupsShot: '「土曜の散歩会」と「パン部」の2つのグループの投稿',
    groupsHeading: 'グループにも中央サーバーは不要',
    groupsText: 'メンバーリストは管理者のインスタンスに保存され、メンバーは各自のインスタンスから投稿します。非公開グループは、外部からは存在もわかりません。',
    reactionsShot: 'Carolの公開リアクションと、公開または削除を選べる非公開のリアクションが付いた投稿',
    reactionsHeading: '絵文字で気持ちを伝える',
    reactionsText:
      '賛成、反対、面白い、心配。絵文字1つで反応できます。通常は投稿者だけに表示されますが、公開すると、その投稿があなたのフォロワーにも共有されます。',
    siteShot: 'Aliceの公開ページ。写真、自己紹介、投稿が並んでいる',
    siteHeading: 'そのまま自分のウェブサイトに',
    siteText: '公開投稿は、あなたのドメインで誰でも読めます。RSSリーダーでも購読できます。[デモページを見る](https://alice.atoll.land/)',

    runHeading: '単一バイナリ、単一ディレクトリ',
    runText:
      'Atollは、小さなサーバーでも動く単一のバイナリです。ウェブ画面とデータベースを内蔵し、データはすべて1つのディレクトリに保存されるので、コピーもバックアップも移行も簡単です。',
    agentText:
      'AIアシスタントをお使いなら、MCPで接続できます。投稿、タイムラインの整理、過去の投稿の取り込みなど、画面でできることはすべて任せられます。外国語の投稿の翻訳もできます。AIを使わなくても、機能に制限はありません。',
    faq: 'よくある質問を見る',
  },
  networks: [
    { title: '1つの会社が運営', text: 'X、Instagram、Facebook。全員が同じ会社のサーバーを使い、ルールも会社が決めます。' },
    {
      title: '多数の共有サーバー',
      text: 'Mastodon。サーバーを選んで登録し、アカウントはそのサーバーの管理者が管理します。別のサーバーに移ると、過去の投稿は引き継げません。',
    },
    { title: '1人に1つのインスタンス', text: 'Atoll。自分で運用するので、ほかの誰かにアカウントを管理されたり、凍結されたりすることはありません。' },
  ],
  feeds: {
    title: 'タイムライン',
    hours: (n) => `${n}時間前`,
    alice: '手袋を探している間に、入り江の上をガンが20羽飛んでいった。',
    bob: 'パン屋でも鳴き声が聞こえたよ。',
    mei: '枯れた蓮のあいだにゴイサギ。じっと動かない。',
  },
  query: '冬の鳥',
  exchange: {
    post: '入り江の夕暮れ。ガンが20羽飛んでいった…',
    reply: 'パン屋でも鳴き声が聞こえたよ。',
    posts: 'Aliceが投稿',
    postsText: '投稿はAliceのインスタンスに保存されます。これが原本となり、いつでも編集や削除ができます。',
    asks: 'Bobのインスタンスが更新を確認',
    asksText: 'BobはAliceをフォローしているので、BobのインスタンスはAliceの新しい投稿を数分おきに確認します。ポッドキャストアプリが新しいエピソードを確認するのと同じです。',
    asksNote: 'bob.exampleです。新しい投稿はありますか？',
    answers: 'Aliceのインスタンスが投稿を返す',
    answersText: 'Bobに公開されている投稿だけを返します。それ以外の投稿については、あることも伝えません。',
    answersNote: '新しい投稿が1件あります。',
    replies: 'Bobが返信',
    repliesText: '返信はBobのインスタンスに保存されます。同時にAliceのインスタンスへ通知され、Aliceの投稿の下に表示されます。',
    repliesNote: 'Bobさんが投稿に返信しました。',
  },
}
