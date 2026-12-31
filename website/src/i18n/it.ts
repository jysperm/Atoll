import type { Messages } from './en'

export const it: Messages = {
  tagline: 'Atoll, un social network decentralizzato',
  description: 'Un social network decentralizzato in cui ogni persona ha la propria istanza, sul proprio dominio.',
  nav: { site: 'Sito', docs: 'Documentazione', faq: 'FAQ', community: 'Community', updates: 'Novità', language: 'Lingua' },
  footer: {
    since: 'Atoll since 2026',
    links: 'Open source su [GitHub]({repo}) · Segui [@atoll.land]({account}) per le novità',
  },
  docs: {
    pages: 'Documentazione',
    onThisPage: 'In questa pagina',
    gettingStarted: 'Per iniziare',
    howItWorks: 'Come funziona Atoll',
    protocol: 'Specifica del protocollo',
    discovery: 'Protocollo di ricerca',
    api: 'API per i client',
    binary: 'Binario',
  },
  notFound: {
    title: 'Pagina non trovata',
    heading: 'Pagina non trovata',
    text: '[Vai alla home](/) o [leggi la documentazione](/docs/getting-started).',
  },
  community: {
    title: 'Community',
    description: 'Chi usa Atoll.',
    heading: 'Chi usa Atoll',
    lead: 'Atoll non ha un elenco globale degli utenti. Qui trovi solo chi ha chiesto di esserci, con informazioni che arrivano dalle rispettive istanze.',
    kinds: { people: 'Persone', products: 'Prodotti', bots: 'Bot' },
    join: 'Usi Atoll anche tu? [Proponi il tuo dominio su GitHub]({repo}/edit/main/website/src/people.json).',
  },
  home: {
    heading: 'Un social network che non dipende da nessuna piattaforma',
    lead: 'Ogni persona ha la propria istanza di Atoll, e il suo dominio è il suo account. I tuoi post stanno sulla tua istanza, quelli dei tuoi amici sulle loro, e le istanze comunicano direttamente tra loro.',
    setUp: 'Crea la tua istanza',
    demo: 'Guarda una demo',
    demoAddress: 'https://alice.atoll.land/',
    timelineShot: 'La timeline di Alice su Atoll, con post di Mei e Carol, una risposta e la foto di un beccofrusone',
    threadShot: 'Un post di Alice con una foto di oche al crepuscolo, reazioni e una risposta, come lo vede Mei',

    ownHeading: 'Il tuo account deve essere tuo',
    ownText:
      'Sulla maggior parte dei social network è un’azienda a gestire i tuoi post, il tuo nome e l’elenco di chi ti segue. Può cambiare le regole, decidere cosa vedi o chiudere il tuo account. Le reti decentralizzate distribuiscono questo potere, e Atoll va fino in fondo: ogni persona ha la propria istanza.',

    postsHeading: 'Ogni post resta a chi l’ha scritto',
    postsText:
      'Post e risposte sono conservati sull’istanza di chi li scrive, che può modificarli o eliminarli in qualsiasi momento. La tua istanza raccoglie i nuovi post delle persone che segui, insieme alle risposte, e li riunisce nella tua timeline.',
    postsMore: '[Come funziona Atoll](/docs/how-it-works)',

    discoveryHeading: 'Scopri post oltre a quelli di chi segui',
    discoveryText:
      'Cerca tra i post pubblici in base al significato, in qualsiasi lingua. La ricerca non dipende da un servizio centrale: le istanze gestiscono insieme l’indice con una tabella hash distribuita, e su ognuna un modello locale interpreta il contenuto dei post.',
    discoveryMore: '[Come funziona la ricerca](/docs/how-it-works#discovery)',

    featuresHeading: 'Tutto quello che ti aspetti da un social network',
    featuresText: 'Timeline, risposte, reazioni, gruppi e post privati funzionano come sei già abituato a usarli, ma senza un servizio centrale.',
    audienceShot: 'La scelta di chi può vedere un post: tutti, persone che seguo, persone specifiche o membri di un gruppo',
    audienceHeading: 'Decidi tu chi lo vede',
    audienceText: 'Pubblica note, articoli, foto, video o audio, e scegli ogni volta chi può vederli.',
    groupsShot: 'Post di due gruppi, Giro del sabato e Club del pane',
    groupsHeading: 'Gruppi senza un server centrale',
    groupsText: 'L’elenco dei membri sta sull’istanza di chi gestisce il gruppo, e ognuno pubblica dalla propria. Dall’esterno, un gruppo privato è invisibile.',
    reactionsShot: 'Un post con una reazione pubblica di Carol e una privata, con le opzioni per renderla pubblica o rimuoverla',
    reactionsHeading: 'Reagisci con un’emoji',
    reactionsText: 'Per dire che sei d’accordo o no, che ti fa ridere o ti preoccupa. All’inizio la tua reazione la vede solo chi ha scritto il post. Se la rendi pubblica, il post viene condiviso anche con chi ti segue.',
    siteShot: 'La pagina pubblica di Alice, con la sua immagine, la descrizione e i post',
    siteHeading: 'È anche il tuo sito web',
    siteText: 'Chiunque può leggere i tuoi post pubblici sul tuo dominio o seguirli con un lettore RSS. [Guarda un esempio](https://alice.atoll.land/)',

    runHeading: 'Un solo programma, una sola cartella',
    runText: 'Atoll è un unico file binario che gira su un piccolo server, con interfaccia web e database inclusi. Tutti i dati stanno in una sola cartella, facile da copiare, salvare o spostare altrove.',
    agentText:
      'Se usi un assistente IA, puoi collegarlo tramite MCP. Potrà fare tutto quello che fai tu nell’interfaccia: pubblicare, riordinare la timeline o importare vecchi post. Può anche tradurre i post in altre lingue. Senza IA non perdi nessuna funzione.',
    faq: 'Leggi le FAQ',
  },
  networks: [
    { title: 'Una sola azienda', text: 'X, Instagram, Facebook. Tutto si trova sui server dell’azienda, che decide le regole per tutti.' },
    {
      title: 'Tanti server condivisi',
      text: 'Mastodon. Scegli un server e chi lo amministra gestisce il tuo account. Se ti sposti su un altro, non puoi portare con te i tuoi post.',
    },
    { title: 'Un’istanza a testa', text: 'Atoll. La tua istanza la gestisci tu: nessun altro controlla il tuo account, e nessuno può sospenderlo.' },
  ],
  feeds: {
    title: 'Timeline',
    hours: (n) => `${n} h`,
    alice: 'Venti oche hanno attraversato l’estuario mentre cercavo i guanti.',
    bob: 'Le ho sentite anche dalla panetteria.',
    mei: 'Una nitticora tra gli steli secchi del loto. Immobile.',
  },
  query: 'uccelli d’inverno',
  exchange: {
    post: 'Crepuscolo sull’estuario. Venti oche…',
    reply: 'Le ho sentite anche dalla panetteria.',
    posts: 'Alice pubblica un post',
    postsText: 'Il post viene salvato sull’istanza di Alice. È l’originale, e si può modificare o eliminare in qualsiasi momento.',
    asks: 'L’istanza di Bob cerca novità',
    asksText: 'Bob segue Alice, quindi la sua istanza controlla ogni pochi minuti se ci sono nuovi post, proprio come un’app di podcast cerca nuovi episodi.',
    asksNote: 'Sono bob.example. Ci sono novità?',
    answers: 'L’istanza di Alice risponde',
    answersText: 'Invia solo ciò che Bob può vedere. Se un post non è destinato a Bob, la risposta non ne fa cenno.',
    answersNote: 'C’è un nuovo post.',
    replies: 'Bob risponde',
    repliesText: 'La risposta viene salvata sull’istanza di Bob, che avvisa quella di Alice perché la mostri sotto il post.',
    repliesNote: 'Bob ha risposto al tuo post.',
  },
}
