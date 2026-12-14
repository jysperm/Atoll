package app

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/jysperm/Atoll/internal/wire"
)

// Insights tell the owner how far their content reaches, from the requests
// other instances make. A signed request names the domain of the one person
// behind it, so people can be counted without any other means of tracking.
//
// A request does not say whether someone opened a post or their instance
// fetched it by itself, for example to show it above a reply. The owner chose
// not to have the protocol tell the two apart, so these are visitors, not readers.
//
// Days are those of the server's time zone.

const (
	// How long it is kept who visited, today included. Within it a person is
	// counted once over several days; of earlier days only the numbers remain.
	visitDays = 90
	// Who pulled the feed within this many days counts as an active subscriber.
	activeDays = 7

	maxInsightDays  = 366
	maxInsightPosts = 50

	insightsSettledKey = "insights_settled"
)

func (a *App) today() string { return a.now().Format(time.DateOnly) }

func shiftDay(day string, n int) string {
	t, _ := time.Parse(time.DateOnly, day)
	return t.AddDate(0, 0, n).Format(time.DateOnly)
}

// startOf is the moment a day begins.
func (a *App) startOf(day string) int64 {
	t, _ := time.ParseInLocation(time.DateOnly, day, a.now().Location())
	return t.UnixMilli()
}

func (a *App) dayOf(ms int64) string {
	return time.UnixMilli(ms).In(a.now().Location()).Format(time.DateOnly)
}

// RecordFeedVisit counts a request for the owner's feed. requester is "" for
// an anonymous one. subscribed tells that it asked for what is new, which only
// those do who pull the feed regularly.
func (a *App) RecordFeedVisit(ctx context.Context, requester string, subscribed bool) {
	a.recordVisit(ctx, "", requester, subscribed)
}

// RecordPostVisit counts a request for one of the owner's posts on its own.
// Items that are not posts, such as follows, are fetched only to check them.
func (a *App) RecordPostVisit(ctx context.Context, id, requester string) {
	a.recordVisit(ctx, id, requester, false)
}

func (a *App) recordVisit(ctx context.Context, itemID, requester string, subscribed bool) {
	if a.isSelf(requester) {
		return
	}
	_, err := a.db.ExecContext(ctx, `
		INSERT INTO visits (day, item_id, domain, requests, follower, subscribed)
		SELECT ?1, ?2, ?3, 1, EXISTS (SELECT 1 FROM followers WHERE domain = ?3), ?4
		WHERE ?2 = '' OR EXISTS (SELECT 1 FROM items WHERE id = ?2 AND listed = 1 AND deleted_at IS NULL)
		ON CONFLICT (day, item_id, domain) DO UPDATE SET
			requests = requests + 1, follower = excluded.follower, subscribed = MAX(subscribed, excluded.subscribed)`,
		a.today(), itemID, requester, subscribed)
	if err != nil {
		a.log.Warn("recording a visit", "error", err)
	}
}

// recordFollowers notes that followers came (n > 0) or went. The list of
// followers holds only those who are there now.
func (a *App) recordFollowers(ctx context.Context, n int64) {
	_, err := a.db.ExecContext(ctx, `
		INSERT INTO daily_stats (day, followers_gained, followers_lost) VALUES (?, ?, ?)
		ON CONFLICT (day) DO UPDATE SET followers_gained = followers_gained + excluded.followers_gained,
			followers_lost = followers_lost + excluded.followers_lost`, a.today(), max(n, 0), max(-n, 0))
	if err != nil {
		a.log.Warn("recording followers", "error", err)
	}
}

// settleInsights works out the numbers of each day since it last ran, that
// day included, and then drops visits that are too old to keep.
func (a *App) settleInsights(ctx context.Context) error {
	today := a.today()
	return a.tx(ctx, func(tx *sql.Tx) error {
		day := today
		err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, insightsSettledKey).Scan(&day)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		day = max(day, shiftDay(today, 1-visitDays))
		for ; day <= today; day = shiftDay(day, 1) {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO daily_stats (day, subscribers, feed_visitors, feed_non_followers, feed_requests,
					post_visitors, post_non_followers, post_requests)
				SELECT ?1, (SELECT COUNT(DISTINCT domain) FROM visits WHERE item_id = '' AND subscribed = 1 AND domain <> '' AND day BETWEEN ?2 AND ?1),
					COUNT(DISTINCT CASE WHEN item_id = '' AND domain <> '' THEN domain END),
					COUNT(DISTINCT CASE WHEN item_id = '' AND domain <> '' AND NOT follower THEN domain END),
					COALESCE(SUM(CASE WHEN item_id = '' THEN requests END), 0),
					COUNT(DISTINCT CASE WHEN item_id <> '' AND domain <> '' THEN domain END),
					COUNT(DISTINCT CASE WHEN item_id <> '' AND domain <> '' AND NOT follower THEN domain END),
					COALESCE(SUM(CASE WHEN item_id <> '' THEN requests END), 0)
				FROM visits WHERE day = ?1
				ON CONFLICT (day) DO UPDATE SET subscribers = excluded.subscribers,
					feed_visitors = excluded.feed_visitors, feed_non_followers = excluded.feed_non_followers, feed_requests = excluded.feed_requests,
					post_visitors = excluded.post_visitors, post_non_followers = excluded.post_non_followers, post_requests = excluded.post_requests`,
				day, shiftDay(day, 1-activeDays)); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO daily_post_stats (item_id, day, visitors, non_followers, requests, new_visitors, new_non_followers)
				SELECT item_id, day, SUM(domain <> ''), SUM(domain <> '' AND NOT follower), SUM(requests),
					SUM(domain <> '' AND first), SUM(domain <> '' AND first AND NOT follower)
				FROM (SELECT v.*, NOT EXISTS (
						SELECT 1 FROM visits e WHERE e.item_id = v.item_id AND e.domain = v.domain AND e.day < v.day) AS first
					FROM visits v WHERE v.day = ? AND v.item_id <> '')
				GROUP BY item_id
				ON CONFLICT (item_id, day) DO UPDATE SET visitors = excluded.visitors, non_followers = excluded.non_followers,
					requests = excluded.requests, new_visitors = excluded.new_visitors, new_non_followers = excluded.new_non_followers`,
				day); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO settings (key, value) VALUES (?, ?)
			ON CONFLICT (key) DO UPDATE SET value = excluded.value`, insightsSettledKey, today); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM visits WHERE day < ?`, shiftDay(today, 1-visitDays))
		return err
	})
}

type Reach struct {
	Visitors     *int `json:"visitors,omitempty" jsonschema:"different people, by the domains that signed the requests"`
	NonFollowers *int `json:"non_followers,omitempty" jsonschema:"those of the visitors who were not public followers on a day they came; people who follow quietly are among them"`
	Requests     int  `json:"requests" jsonschema:"all requests, also anonymous and repeated ones"`
}

type Interactions struct {
	Replies   int `json:"replies"`
	Quotes    int `json:"quotes"`
	Reactions int `json:"reactions" jsonschema:"public and private ones"`
}

func (n Interactions) total() int { return n.Replies + n.Quotes + n.Reactions }

func (n *Interactions) add(rel string) {
	switch rel {
	case wire.RelReply:
		n.Replies++
	case wire.RelQuote:
		n.Quotes++
	case wire.RelReaction:
		n.Reactions++
	}
}

type InsightDay struct {
	Day string `json:"day"`
	// Absent for days before the instance began to count.
	Subscribers *int   `json:"subscribers,omitempty"`
	Feed        *Reach `json:"feed,omitempty"`
	Posts       *Reach `json:"posts,omitempty"`

	Followers       int          `json:"followers" jsonschema:"public followers at the end of the day"`
	FollowersGained int          `json:"followers_gained"`
	FollowersLost   int          `json:"followers_lost"`
	Interactions    Interactions `json:"interactions"`
}

type PostInsight struct {
	Post         *Post        `json:"post"`
	Reach        Reach        `json:"reach"`
	Interactions Interactions `json:"interactions"`
}

type Insights struct {
	From     string `json:"from" jsonschema:"first day, such as 2026-12-01"`
	To       string `json:"to" jsonschema:"last day"`
	Since    string `json:"since" jsonschema:"the first day there is anything about"`
	Today    string `json:"today"`
	TimeZone string `json:"time_zone" jsonschema:"the server's offset from UTC, which days follow"`

	// Over the whole period.
	Subscribers     *int         `json:"subscribers,omitempty" jsonschema:"active subscribers at the end of the period: people whose instance pulled the feed in the last 7 days, whether they follow publicly or quietly"`
	Followers       int          `json:"followers" jsonschema:"public followers at the end of the period"`
	FollowersGained int          `json:"followers_gained"`
	FollowersLost   int          `json:"followers_lost"`
	Feed            *Reach       `json:"feed,omitempty" jsonschema:"requests for the feed, without those for groups. Visitors are absent when the period starts more than 90 days ago: the numbers of single days cannot be added up, since the same person can come on several"`
	Posts           *Reach       `json:"posts,omitempty" jsonschema:"requests for single posts, made when someone opens one but also by instances on their own. Visitors are absent as for the feed"`
	Interactions    Interactions `json:"interactions"`

	Days     []InsightDay  `json:"days"`
	TopPosts []PostInsight `json:"top_posts" jsonschema:"the posts with the most visitors or interactions in the period; at most 50"`
}

type InsightsQuery struct {
	Days  int    `json:"days,omitempty" jsonschema:"length of the period, 28 by default and at most 366"`
	Until string `json:"until,omitempty" jsonschema:"last day of the period, such as 2026-12-31; today when left out"`
	Sort  string `json:"sort,omitempty" jsonschema:"what top_posts is sorted by: visitors (default) or interactions"`
}

// Insights reports on a period.
func (a *App) Insights(ctx context.Context, q InsightsQuery) (*Insights, error) {
	if q.Days == 0 {
		q.Days = 28
	}
	if q.Days < 1 || q.Days > maxInsightDays {
		return nil, invalid("days must be between 1 and %d", maxInsightDays)
	}
	if !slices.Contains([]string{"", "visitors", "interactions"}, q.Sort) {
		return nil, invalid("sort must be visitors or interactions")
	}
	today := a.today()
	if q.Until == "" {
		q.Until = today
	}
	if _, err := time.Parse(time.DateOnly, q.Until); err != nil {
		return nil, invalid("until must be a day, such as 2026-12-31")
	}
	if err := a.settleInsights(ctx); err != nil {
		return nil, err
	}
	out := &Insights{To: min(q.Until, today), Today: today, TimeZone: a.now().Format("-07:00")}
	out.From = shiftDay(out.To, 1-q.Days)

	var first sql.NullString
	var firstMention sql.NullInt64
	err := a.db.QueryRowContext(ctx, `SELECT (SELECT MIN(day) FROM daily_stats), (SELECT MIN(m.created_at) FROM mentions m WHERE `+isInteraction+`)`,
		a.cfg.Domain).Scan(&first, &firstMention)
	if err != nil {
		return nil, err
	}
	if out.Since = first.String; firstMention.Valid {
		out.Since = min(out.Since, a.dayOf(firstMention.Int64))
	}

	index := map[string]int{}
	for day := out.From; day <= out.To; day = shiftDay(day, 1) {
		index[day] = len(out.Days)
		out.Days = append(out.Days, InsightDay{Day: day})
	}
	measured := false
	err = a.each(ctx, `
		SELECT day, subscribers, followers_gained, followers_lost,
			feed_visitors, feed_non_followers, feed_requests, post_visitors, post_non_followers, post_requests
		FROM daily_stats WHERE day BETWEEN ? AND ? ORDER BY day`, []any{out.From, out.To}, func(s scanner) error {
		var day string
		var subscribers sql.NullInt64
		var gained, lost int
		feed, posts := Reach{Visitors: new(0), NonFollowers: new(0)}, Reach{Visitors: new(0), NonFollowers: new(0)}
		if err := s.Scan(&day, &subscribers, &gained, &lost, feed.Visitors, feed.NonFollowers, &feed.Requests,
			posts.Visitors, posts.NonFollowers, &posts.Requests); err != nil {
			return err
		}
		d := &out.Days[index[day]]
		d.FollowersGained, d.FollowersLost = gained, lost
		out.FollowersGained += gained
		out.FollowersLost += lost
		if !subscribers.Valid {
			return nil
		}
		d.Subscribers, d.Feed, d.Posts = new(int(subscribers.Int64)), &feed, &posts
		if !measured {
			out.Feed, out.Posts, measured = &Reach{}, &Reach{}, true
		}
		out.Subscribers = d.Subscribers
		out.Feed.Requests += feed.Requests
		out.Posts.Requests += posts.Requests
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Backwards from how many there are now.
	err = a.db.QueryRowContext(ctx, `
		SELECT (SELECT COUNT(*) FROM followers) - COALESCE(SUM(followers_gained - followers_lost), 0) FROM daily_stats WHERE day > ?`,
		out.To).Scan(&out.Followers)
	if err != nil {
		return nil, err
	}
	followers := out.Followers
	for i := len(out.Days) - 1; i >= 0; i-- {
		d := &out.Days[i]
		d.Followers = max(followers, 0)
		followers -= d.FollowersGained - d.FollowersLost
	}

	detailed := out.From >= shiftDay(today, 1-visitDays)
	if detailed && measured {
		for _, part := range []struct {
			reach *Reach
			cond  string
		}{{out.Feed, `item_id = ''`}, {out.Posts, `item_id <> ''`}} {
			part.reach.Visitors, part.reach.NonFollowers = new(0), new(0)
			err := a.db.QueryRowContext(ctx, `
				SELECT COUNT(DISTINCT domain), COUNT(DISTINCT CASE WHEN NOT follower THEN domain END)
				FROM visits WHERE domain <> '' AND day BETWEEN ? AND ? AND `+part.cond, out.From, out.To).
				Scan(part.reach.Visitors, part.reach.NonFollowers)
			if err != nil {
				return nil, err
			}
		}
	}

	posts := map[string]*PostInsight{}
	at := func(url string) *PostInsight {
		if posts[url] == nil {
			posts[url] = &PostInsight{Reach: Reach{Visitors: new(0), NonFollowers: new(0)}}
		}
		return posts[url]
	}
	// Without the visits themselves, whoever came for the first time.
	perPost := `SELECT item_id, SUM(new_visitors), SUM(new_non_followers), SUM(requests) FROM daily_post_stats
		WHERE day BETWEEN ? AND ? GROUP BY item_id`
	if detailed {
		perPost = `SELECT item_id, COUNT(DISTINCT NULLIF(domain, '')), COUNT(DISTINCT CASE WHEN NOT follower THEN NULLIF(domain, '') END), SUM(requests)
			FROM visits WHERE day BETWEEN ? AND ? AND item_id <> '' GROUP BY item_id`
	}
	err = a.each(ctx, perPost, []any{out.From, out.To}, func(s scanner) error {
		var id string
		var r Reach
		if err := s.Scan(&id, &r.Visitors, &r.NonFollowers, &r.Requests); err != nil {
			return err
		}
		at(a.itemURL(id)).Reach = r
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = a.eachInteraction(ctx, `m.created_at >= ? AND m.created_at < ?`, []any{a.startOf(out.From), a.startOf(shiftDay(out.To, 1))},
		func(target, rel, day string) {
			out.Interactions.add(rel)
			out.Days[index[day]].Interactions.add(rel)
			at(target).Interactions.add(rel)
		})
	if err != nil {
		return nil, err
	}
	out.TopPosts, err = a.topPosts(ctx, posts, q.Sort)
	return out, err
}

func (a *App) topPosts(ctx context.Context, posts map[string]*PostInsight, sort string) ([]PostInsight, error) {
	urls := make([]string, 0, len(posts))
	for u := range posts {
		urls = append(urls, u)
	}
	slices.SortFunc(urls, func(x, y string) int {
		p, q := posts[x], posts[y]
		visitors := cmp.Compare(*q.Reach.Visitors, *p.Reach.Visitors)
		interactions := cmp.Compare(q.Interactions.total(), p.Interactions.total())
		first := visitors
		if sort == "interactions" {
			first = interactions
		}
		return cmp.Or(first, visitors, interactions, cmp.Compare(q.Reach.Requests, p.Reach.Requests), cmp.Compare(x, y))
	})
	out := []PostInsight{}
	for chunk := range slices.Chunk(urls, maxInsightPosts) {
		loaded, err := a.postsByID(ctx, chunk)
		if err != nil {
			return nil, err
		}
		for _, u := range chunk {
			// A deleted post still counts in the totals.
			if p := loaded[u]; p != nil && !p.Deleted && len(out) < maxInsightPosts {
				posts[u].Post = p
				out = append(out, *posts[u])
			}
		}
		if len(out) == maxInsightPosts {
			break
		}
	}
	return out, nil
}

// isInteraction is a condition on "mentions m" for what others did with the
// owner's posts. It takes the owner's domain.
const isInteraction = `m.rel IN ('reply', 'quote', 'reaction') AND m.status = 'visible' AND m.domain <> ?`

func (a *App) eachInteraction(ctx context.Context, cond string, args []any, fn func(target, rel, day string)) error {
	return a.each(ctx, `SELECT m.target, m.rel, m.created_at FROM mentions m WHERE `+isInteraction+` AND `+cond,
		append([]any{a.cfg.Domain}, args...), func(s scanner) error {
			var target, rel string
			var created int64
			if err := s.Scan(&target, &rel, &created); err != nil {
				return err
			}
			fn(target, rel, a.dayOf(created))
			return nil
		})
}

type PostInsightDay struct {
	Day          string       `json:"day"`
	Reach        Reach        `json:"reach"`
	Interactions Interactions `json:"interactions"`
}

type PostInsights struct {
	Reach        Reach            `json:"reach" jsonschema:"since the post was published, or since the instance began to count. Someone who comes back after more than 90 days counts again"`
	Interactions Interactions     `json:"interactions"`
	Days         []PostInsightDay `json:"days" jsonschema:"days on which anything happened, oldest first"`
	Today        string           `json:"today"`
	TimeZone     string           `json:"time_zone" jsonschema:"the server's offset from UTC, which days follow"`
}

// PostInsights reports on one of the owner's posts, over all time.
func (a *App) PostInsights(ctx context.Context, url string) (*PostInsights, error) {
	post, err := a.OwnPost(ctx, url)
	if err != nil {
		return nil, err
	}
	if post.Deleted {
		return nil, ErrNotFound
	}
	if err := a.settleInsights(ctx); err != nil {
		return nil, err
	}
	visitors, nonFollowers := 0, 0
	out := &PostInsights{Reach: Reach{Visitors: &visitors, NonFollowers: &nonFollowers}, Days: []PostInsightDay{},
		Today: a.today(), TimeZone: a.now().Format("-07:00")}
	days := map[string]*PostInsightDay{}
	localID, _ := a.localItemID(post.URL)
	err = a.each(ctx, `SELECT day, visitors, non_followers, requests, new_visitors, new_non_followers FROM daily_post_stats WHERE item_id = ?`,
		[]any{localID}, func(s scanner) error {
			d := &PostInsightDay{}
			var newVisitors, newNonFollowers int
			if err := s.Scan(&d.Day, &d.Reach.Visitors, &d.Reach.NonFollowers, &d.Reach.Requests, &newVisitors, &newNonFollowers); err != nil {
				return err
			}
			visitors += newVisitors
			nonFollowers += newNonFollowers
			out.Reach.Requests += d.Reach.Requests
			days[d.Day] = d
			return nil
		})
	if err != nil {
		return nil, err
	}
	err = a.eachInteraction(ctx, `m.target = ?`, []any{post.URL}, func(_, rel, day string) {
		if days[day] == nil {
			days[day] = &PostInsightDay{Day: day, Reach: Reach{Visitors: new(0), NonFollowers: new(0)}}
		}
		days[day].Interactions.add(rel)
		out.Interactions.add(rel)
	})
	if err != nil {
		return nil, err
	}
	for _, d := range days {
		out.Days = append(out.Days, *d)
	}
	slices.SortFunc(out.Days, func(x, y PostInsightDay) int { return cmp.Compare(x.Day, y.Day) })
	return out, nil
}
