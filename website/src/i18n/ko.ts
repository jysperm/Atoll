import type { Messages } from './en'

export const ko: Messages = {
  tagline: 'Atoll, 탈중앙화 SNS',
  description: '각자 자신의 도메인으로 자신의 인스턴스를 운영하는 탈중앙화 SNS입니다.',
  nav: { site: '사이트', docs: '문서', faq: '자주 묻는 질문', community: '커뮤니티', updates: '소식', language: '언어' },
  footer: {
    since: 'Atoll since 2026',
    links: '[GitHub]({repo})에서 오픈 소스로 공개되어 있습니다. 새 소식은 [@atoll.land]({account})에서 확인하세요.',
  },
  docs: {
    pages: '문서',
    onThisPage: '목차',
    gettingStarted: '시작하기',
    howItWorks: 'Atoll의 작동 방식',
    protocol: '프로토콜 명세',
    discovery: '탐색 프로토콜',
    api: '클라이언트 API',
    binary: '바이너리',
  },
  notFound: {
    title: '페이지를 찾을 수 없습니다',
    heading: '페이지를 찾을 수 없습니다',
    text: '[홈으로 이동](/)하거나 [문서](/docs/getting-started)를 확인해 보세요.',
  },
  community: {
    title: '커뮤니티',
    description: 'Atoll을 사용하는 사람들.',
    heading: 'Atoll을 사용하는 사람들',
    lead: 'Atoll에는 전체 사용자 목록이 없습니다. 여기에는 등록을 희망한 사람만 표시되며, 정보는 각자의 인스턴스에서 가져옵니다.',
    kinds: { people: '개인', products: '제품', bots: '봇' },
    join: 'Atoll을 사용하고 있나요? [GitHub에서 도메인 등록을 신청]({repo}/edit/main/website/src/people.json)할 수 있습니다.',
  },
  home: {
    heading: '플랫폼에 의존하지 않는 SNS',
    lead: '각자 자신의 Atoll 인스턴스를 운영하고, 도메인을 계정으로 사용합니다. 내 게시물은 내 인스턴스에, 친구의 게시물은 친구의 인스턴스에 저장되며, 인스턴스끼리 직접 통신합니다.',
    setUp: '내 인스턴스 만들기',
    demo: '데모 보기',
    demoAddress: 'https://alice.atoll.land/',
    timelineShot: 'Atoll에서 본 Alice의 타임라인. Mei와 Carol의 게시물, 답글, 여새 사진이 있다',
    threadShot: 'Mei가 보는 Alice의 게시물. 해 질 녘 기러기 사진에 반응과 답글이 달려 있다',

    ownHeading: '내 계정은 내가 관리합니다',
    ownText:
      '대부분의 SNS에서는 게시물과 이름, 팔로워 목록을 한 회사가 관리합니다. 회사가 규칙이나 화면에 보이는 내용을 바꿀 수도 있고, 계정을 정지할 수도 있습니다. 탈중앙화 네트워크는 이런 권한을 분산합니다. Atoll은 여기서 더 나아가 한 사람이 하나의 인스턴스를 갖도록 했습니다.',

    postsHeading: '게시물은 작성자가 직접 관리합니다',
    postsText:
      '게시물과 답글은 모두 작성자의 인스턴스에 저장되며, 언제든지 수정하거나 삭제할 수 있습니다. 내 인스턴스는 팔로우하는 사람들의 새 게시물과 거기에 달린 답글을 각 인스턴스에서 가져와 하나의 타임라인으로 보여 줍니다.',
    postsMore: '[Atoll의 작동 방식 알아보기](/docs/how-it-works)',

    discoveryHeading: '팔로우하지 않는 사람의 글도 발견하세요',
    discoveryText:
      '언어에 상관없이 의미로 공개 게시물을 검색할 수 있습니다. 검색에 중앙 서비스는 필요 없습니다. 색인은 인스턴스들이 분산 해시 테이블로 함께 관리하고, 게시물의 내용은 각 인스턴스의 로컬 모델이 분석합니다.',
    discoveryMore: '[탐색의 작동 방식 알아보기](/docs/how-it-works#discovery)',

    featuresHeading: 'SNS에 필요한 기능은 모두 있습니다',
    featuresText: '타임라인, 답글, 반응, 그룹, 비공개 게시물까지 익숙한 방식 그대로 사용할 수 있습니다. 중앙 서비스에 의존하지 않는다는 점만 다릅니다.',
    audienceShot: '게시물을 볼 사람을 고르는 화면. 전체 공개, 내가 팔로우하는 사람, 특정한 사람, 그룹 멤버 중에서 선택할 수 있다',
    audienceHeading: '공개 범위는 게시물마다 따로',
    audienceText: '짧은 글, 긴 글, 사진, 동영상, 오디오를 올리고, 게시물마다 누가 볼 수 있는지 정할 수 있습니다.',
    groupsShot: '토요 산책과 빵 모임, 두 그룹의 게시물',
    groupsHeading: '중앙 서버가 필요 없는 그룹',
    groupsText: '멤버 목록은 운영자의 인스턴스에 저장되고, 멤버는 각자의 인스턴스에서 글을 올립니다. 비공개 그룹은 외부에서 존재조차 알 수 없습니다.',
    reactionsShot: 'Carol의 공개 반응과, 공개하거나 삭제할 수 있는 비공개 반응이 달린 게시물',
    reactionsHeading: '이모지로 표현하는 반응',
    reactionsText:
      '공감, 반대, 웃음, 걱정을 이모지 하나로 표현할 수 있습니다. 기본적으로 작성자만 볼 수 있으며, 반응을 공개하면 게시물이 내 팔로워에게도 공유됩니다.',
    siteShot: 'Alice의 공개 페이지. 사진과 소개, 게시물이 있다',
    siteHeading: '내 웹사이트로도 쓸 수 있습니다',
    siteText: '누구나 내 도메인에서 공개 게시물을 보거나 RSS 리더로 구독할 수 있습니다. [데모 페이지 보기](https://alice.atoll.land/)',

    runHeading: '단일 바이너리, 단일 디렉터리',
    runText:
      'Atoll은 작은 서버에서도 실행되는 단일 바이너리입니다. 웹 화면과 데이터베이스가 내장되어 있고, 모든 데이터가 한 디렉터리에 저장되어 복사와 백업, 이전이 간편합니다.',
    agentText:
      'AI 어시스턴트를 사용한다면 MCP로 연결할 수 있습니다. 글쓰기, 타임라인 정리, 예전 글 가져오기 등 화면에서 할 수 있는 일을 모두 맡길 수 있습니다. 외국어 게시물도 번역해 줍니다. AI를 사용하지 않아도 기능에는 제한이 없습니다.',
    faq: '자주 묻는 질문 보기',
  },
  networks: [
    { title: '한 회사가 운영', text: 'X, Instagram, Facebook. 모두가 한 회사의 서버를 사용하고, 규칙도 그 회사가 정합니다.' },
    {
      title: '여러 개의 공용 서버',
      text: 'Mastodon. 서버를 골라 가입하며, 계정은 서버 관리자가 관리합니다. 다른 서버로 옮기면 예전 게시물은 가져갈 수 없습니다.',
    },
    { title: '1인 1인스턴스', text: 'Atoll. 인스턴스를 직접 운영합니다. 다른 사람이 내 계정을 통제하거나 정지할 수 없습니다.' },
  ],
  feeds: {
    title: '타임라인',
    hours: (n) => `${n}시간 전`,
    alice: '장갑을 찾는 사이에 기러기 스무 마리가 바다 위로 지나갔다.',
    bob: '빵집에서도 울음소리가 들렸어.',
    mei: '시든 연꽃 줄기 사이에 해오라기 한 마리. 꼼짝도 안 한다.',
  },
  query: '겨울 새',
  exchange: {
    post: '해 질 녘 바다. 기러기 스무 마리가…',
    reply: '빵집에서도 울음소리가 들렸어.',
    posts: 'Alice가 글을 올립니다',
    postsText: '게시물은 Alice의 인스턴스에 저장됩니다. 이것이 원본이며, 언제든지 수정하거나 삭제할 수 있습니다.',
    asks: 'Bob의 인스턴스가 새 글을 확인합니다',
    asksText: 'Bob은 Alice를 팔로우하므로, Bob의 인스턴스가 몇 분마다 Alice의 새 글을 확인합니다. 팟캐스트 앱이 새 에피소드를 확인하는 것과 같습니다.',
    asksNote: 'bob.example입니다. 새 글이 있나요?',
    answers: 'Alice의 인스턴스가 새 글을 보냅니다',
    answersText: 'Bob에게 공개된 게시물만 보냅니다. 그 밖의 게시물은 있다는 사실도 알리지 않습니다.',
    answersNote: '새 글이 하나 있습니다.',
    replies: 'Bob이 답글을 씁니다',
    repliesText: '답글은 Bob의 인스턴스에 저장됩니다. 동시에 Alice의 인스턴스에 알림이 가고, Alice의 게시물 아래에 답글이 표시됩니다.',
    repliesNote: 'Bob님이 답글을 남겼습니다.',
  },
}
