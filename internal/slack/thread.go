package slack

import (
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/marein/dev-cockpit/internal/chatbot"
	"github.com/marein/dev-cockpit/internal/markdown"
)

const (
	nameLife = time.Hour
	missLife = 5 * time.Minute
	// maxNames bounds the names a session keeps, a full cache starts over.
	maxNames = 2000
	// lookupsPerEvent bounds the names one event looks up, a message that
	// mentions hundreds of people names the rest by their id.
	lookupsPerEvent = 50
	// threadPages bounds how much of a thread is read, 200 messages a page.
	threadPages = 20
)

// name is how the workspace calls a person or a bot.
type name struct {
	text  string
	bot   bool
	until time.Time
}

func (r *session) cached(key string) (name, bool) {
	n, ok := r.names[key]
	return n, ok && time.Now().Before(n.until)
}

func (r *session) remember(key string, n name) name {
	if len(r.names) >= maxNames {
		clear(r.names)
	}
	r.names[key] = n
	return n
}

// person is how the workspace calls a user, and whether the user is a bot,
// the id where Slack does not say.
func (r *session) person(user string) name {
	if n, ok := r.cached(user); ok {
		return n
	}
	n := name{text: user, until: time.Now().Add(missLife)}
	if r.lookups <= 0 {
		return n
	}
	r.lookups--
	var who struct {
		User struct {
			Name    string `json:"name"`
			IsBot   bool   `json:"is_bot"`
			Profile struct {
				DisplayName string `json:"display_name"`
				RealName    string `json:"real_name"`
			} `json:"profile"`
		} `json:"user"`
	}
	if err := r.api.call(r.ctx, "users.info", r.tokens.Bot, url.Values{"user": {user}}, &who); err == nil {
		n.until, n.bot = time.Now().Add(nameLife), who.User.IsBot
		for _, candidate := range []string{who.User.Profile.DisplayName, who.User.Profile.RealName, who.User.Name} {
			if candidate = chatbot.OneLine(candidate, 80); candidate != "" {
				n.text = candidate
				break
			}
		}
	}
	return r.remember(user, n)
}

// botName is how the workspace calls a bot that posts without a user.
func (r *session) botName(bot, fallback string) name {
	key := "bot:" + bot
	if n, ok := r.cached(key); ok {
		return n
	}
	n := name{text: bot, bot: true, until: time.Now().Add(missLife)}
	if f := chatbot.OneLine(fallback, 80); f != "" {
		n.text = f
	}
	if r.lookups <= 0 {
		return n
	}
	r.lookups--
	var info struct {
		Bot struct {
			Name string `json:"name"`
		} `json:"bot"`
	}
	if err := r.api.call(r.ctx, "bots.info", r.tokens.Bot, url.Values{"bot": {bot}}, &info); err == nil {
		n.until = time.Now().Add(nameLife)
		if found := chatbot.OneLine(info.Bot.Name, 80); found != "" {
			n.text = found
		}
	}
	return r.remember(key, n)
}

var mentionShape = regexp.MustCompile(`<@([UW][A-Z0-9]{1,31})(?:\|[^<>]*)?>`)

// readable is a message's text the way it reads in Slack: a mention by the
// name of whom it mentions, Slack's links and escaped marks as typed.
func (r *session) readable(text string) string {
	text = mentionShape.ReplaceAllStringFunc(text, func(m string) string {
		return "@" + markdown.MrkdwnEscape(r.person(mentionShape.FindStringSubmatch(m)[1]).text)
	})
	return fromSlack(text)
}

// shortcodeStart matches a shortcode at the start of a text, but not a time
// as in :10:30.
var shortcodeStart = regexp.MustCompile(`^:(?:[^\s:<>]*[^\s:<>0-9][^\s:<>]*:|[0-9]+:(?:[^0-9]|$))`)

// addressed is a member's words to the bot without the mention of the bot
// they open with, the mention alone where nothing follows it.
func addressed(text string, me identity) string {
	rest := strings.TrimLeft(text, " \t\n")
	end := strings.IndexByte(rest, '>')
	if !strings.HasPrefix(rest, "<@") || end < 0 {
		return text
	}
	if tag := rest[2:end]; tag != me.User && !strings.HasPrefix(tag, me.User+"|") {
		return text
	}
	rest = rest[end+1:]
	for rest != "" && strings.Contains(" \t\n,:", rest[:1]) && !shortcodeStart.MatchString(rest) {
		rest = rest[1:]
	}
	if rest == "" {
		return "@" + markdown.MrkdwnEscape(me.Name)
	}
	return rest
}

// reply is a message of a thread as conversations.replies answers it.
type reply struct {
	Subtype  string          `json:"subtype"`
	User     string          `json:"user"`
	BotID    string          `json:"bot_id"`
	Username string          `json:"username"`
	Text     string          `json:"text"`
	Blocks   json.RawMessage `json:"blocks"`
	TS       string          `json:"ts"`
	ThreadTS string          `json:"thread_ts"`
	Files    []slackFile     `json:"files"`
}

// unseen reads what a thread holds after the message after, from its start
// where that is empty, and before the message before: what the thread's
// assistant has not seen yet. Without a root it reads the top of the
// conversation the same way, newest first as Slack hands it, oldest first as
// it answers. The bot's own messages after since are the words of the
// assistant that goes on, they are left out for it, all of them where since
// is empty.
func (r *session) unseen(channel, root, after, before string, goesOn bool, since string) ([]chatbot.Said, error) {
	me := r.identity()
	o := r.svc.core.Owner()
	method := "conversations.replies"
	if root == "" {
		method = "conversations.history"
	}
	var out []chatbot.Said
	cursor := ""
	for range threadPages {
		fields := url.Values{"channel": {channel}, "latest": {before}, "inclusive": {"false"}, "limit": {"200"}}
		if root != "" {
			fields.Set("ts", root)
		}
		if after != "" {
			fields.Set("oldest", after)
		}
		if cursor != "" {
			fields.Set("cursor", cursor)
		}
		var page struct {
			Messages []reply `json:"messages"`
			Meta     struct {
				Next string `json:"next_cursor"`
			} `json:"response_metadata"`
		}
		if err := r.api.call(r.ctx, method, r.tokens.Bot, fields, &page); err != nil {
			return nil, err
		}
		for _, m := range page.Messages {
			if !slackTS(m.TS) || !chatbot.After(before, m.TS) || (after != "" && !chatbot.After(m.TS, after)) {
				continue
			}
			switch m.Subtype {
			case "", "thread_broadcast", "file_share", "bot_message", "me_message":
			default:
				continue
			}
			mine := (m.User != "" && m.User == me.User) || (m.BotID != "" && m.BotID == me.BotID)
			if mine && goesOn && chatbot.After(m.TS, since) {
				continue
			}
			out = append(out, r.said(m, mine, me, o))
		}
		if cursor = page.Meta.Next; cursor == "" {
			break
		}
	}
	slices.SortStableFunc(out, func(a, b chatbot.Said) int { return a.At.Compare(b.At) })
	return out, nil
}

// said is a message of a thread as the assistant reads it: who wrote it,
// bots and members marked, when, its text and its files.
func (r *session) said(m reply, mine bool, me identity, o chatbot.Owner) chatbot.Said {
	s := chatbot.Said{At: tsTime(m.TS), Text: r.readable(withEmoji(m.Text, m.Blocks))}
	switch {
	case mine:
		s.Name, s.Bot = me.Name, true
	case slackID(m.User):
		n := r.person(m.User)
		s.Name, s.Bot = n.text, n.bot || m.BotID != ""
		_, member := o.May(m.User, me.Team)
		s.Member = member && !s.Bot
	case slackID(m.BotID):
		s.Name, s.Bot = r.botName(m.BotID, m.Username).text, true
	default:
		s.Name, s.Bot = chatbot.OneLine(m.Username, 80), m.BotID != "" || m.Subtype == "bot_message"
	}
	for _, f := range m.Files {
		if label := f.label(); label != "" {
			s.Files = append(s.Files, label)
		}
	}
	return s
}

// tsTime is when a Slack ts was written.
func tsTime(ts string) time.Time {
	secs, frac, _ := strings.Cut(ts, ".")
	s, _ := strconv.ParseInt(secs, 10, 64)
	frac = (frac + "000000000")[:9]
	ns, _ := strconv.ParseInt(frac, 10, 64)
	return time.Unix(s, ns).UTC()
}
