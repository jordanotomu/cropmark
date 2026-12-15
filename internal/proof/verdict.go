package proof

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"

	"github.com/jordanotomu/cropmark/internal/fetch"
	"github.com/jordanotomu/cropmark/internal/guard"
	"github.com/jordanotomu/cropmark/internal/inspect"
	"github.com/jordanotomu/cropmark/internal/rules"
)

// Explain says in plain words why an address could not be opened. It never
// repeats the underlying error, which can name internal addresses.
func Explain(err error) (headline, detail string) {
	var (
		dns     *net.DNSError
		netErr  net.Error
		verify  *tls.CertificateVerificationError
		unknown x509.UnknownAuthorityError
		record  tls.RecordHeaderError
		parse   *url.Error
	)
	switch {
	case errors.Is(err, guard.ErrAddress):
		return "That address is not on the public internet.",
			"This page only opens public sites. To check one on your own machine or network, run “cropmark serve --allow-private” there."
	case errors.Is(err, guard.ErrPort):
		return "That link uses an unusual port.",
			"This page only opens the standard web ports, 80 and 443. To check a development server, run “cropmark serve --allow-private” on your own machine."
	case errors.Is(err, guard.ErrScheme):
		return "That is not a web link.", "Paste an address that starts with http:// or https://."
	case errors.Is(err, guard.ErrCredentials):
		return "That link has a user name or password in it.", "Apps open links without signing in, so paste the link without the part before the @."
	case errors.Is(err, fetch.ErrTooManyRedirects):
		return "That link keeps redirecting.", "It passed the limit on redirects without reaching a page. Apps give up on links like this too."
	case errors.As(err, &dns) && dns.IsNotFound:
		return "That site could not be found.", "No site answers to that name. Check the spelling."
	case errors.As(err, &dns):
		return "That site’s name could not be looked up.", "Its name server did not answer. Try again in a minute."
	case errors.As(err, &verify), errors.As(err, &unknown), errors.As(err, &record):
		return "That site’s security certificate is not valid.", "Apps refuse to open it, so they show no preview. Renew or correct the certificate."
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return "That site took too long to answer.", "Apps give up after a few seconds too, and then show a plain link. Try again, or see why the page is slow."
	case errors.As(err, &parse) && parse.Op == "parse":
		return "That does not look like a link.", "Paste the whole address, like https://example.com/page."
	}
	return "That site did not answer.", "The connection was refused or dropped. Check that the site is up."
}

// Refused builds the proof for a link that was turned away before any check.
func Refused(err error) *Proof {
	p := &Proof{State: Unread}
	p.Headline, p.Detail = Explain(err)
	return p
}

// unread fills in the proof when there is no page to judge.
func (p *Proof) unread(r *inspect.Result) bool {
	p.State = Unread
	switch {
	case r.Meta == nil && r.Cause != nil:
		p.Headline, p.Detail = Explain(r.Cause)
		return true
	case r.Meta == nil:
		p.Headline, p.Detail = "The page could not be read.", clip(r.Error, 200)
		return true
	case r.Page == nil:
		return false
	}
	switch s := r.Page.Status; {
	case s == 401 || s == 403 || s == 429:
		p.Headline = fmt.Sprintf("That site turned the check away with error %d.", s)
		p.Detail = "Some sites block automated visits. If it also blocks the apps, people who share the link see no preview. It may still work in apps the site allows."
		return true
	case s == 404 || s == 410:
		p.Headline = fmt.Sprintf("That page does not exist. The site answered %d.", s)
		p.Detail = "Apps do not build a preview from an error page. Check the link for a typo."
		return true
	case s < 200 || s > 299:
		p.Headline = fmt.Sprintf("That page is broken. The site answered with error %d.", s)
		p.Detail = "Apps do not build a preview from an error page. Fix the page, then check again."
		return true
	}
	mt := r.Page.MediaType()
	if mt != "" && mt != "text/html" && mt != "application/xhtml+xml" && len(r.Meta.Tags) == 0 && r.Meta.Title() == "" {
		p.Headline = "That link is a file, not a page."
		if strings.HasPrefix(mt, "image/") {
			p.Headline = "That link is a picture, not a page."
		}
		p.Detail = "Preview tags only work on web pages. Paste the page that people will share."
		return true
	}
	return false
}

// having returns the apps with any of the given faults.
func having(facts []fact, want ...fault) []fact {
	var out []fact
	for _, f := range facts {
		for _, w := range want {
			if f.fault == w {
				out = append(out, f)
			}
		}
	}
	return out
}

// who names the apps: "All six apps" when it is everyone.
func who(fs []fact, all int) string {
	if len(fs) == all {
		return "All six apps"
	}
	var ids []string
	for _, f := range fs {
		ids = append(ids, f.app.ID)
	}
	return names(ids)
}

// mid is who for the middle of a sentence.
func mid(fs []fact, all int) string {
	if len(fs) == all {
		return "all six apps"
	}
	return who(fs, all)
}

// verb picks the singular form when there is one app.
func verb(fs []fact, one, many string) string {
	if len(fs) == 1 {
		return one
	}
	return many
}

// verdict writes the sentence. It names one thing, the one that costs the
// most, and leaves the rest to the marks and the tag list.
func (p *Proof) verdict(r *inspect.Result, facts []fact) {
	m, n := r.Meta, len(facts)
	say := func(s State, headline, detail string) { p.State, p.Headline, p.Detail = s, headline, detail }

	preview := false
	for _, t := range m.Tags {
		preview = preview || strings.HasPrefix(t.Key, "og:") || strings.HasPrefix(t.Key, "twitter:")
	}
	if !preview {
		if m.Title() != "" {
			say(NoTags, "This page has no preview tags.", "Most apps fall back to the page title on its own. X shows only the link. The tags below give every app a title, a description and a picture.")
		} else {
			say(NoTags, "This page has no preview tags and no title.", "Apps have nothing to show but the address. The tags below give them a title, a description and a picture.")
		}
		return
	}

	if fs := having(facts, noTag); len(fs) == n {
		say(NoPicture, "Your link works, but there is no picture.", "All six apps show text only, which is easy to scroll past. Add a picture shaped like the dashed box.")
		p.Plain = fmt.Sprintf("All six apps show text only, which is easy to scroll past. Add a picture of %d by %d.", rules.Limits.RecommendedWidth, rules.Limits.RecommendedHeight)
		return
	} else if len(fs) > 0 {
		say(Problem, fmt.Sprintf("Your link works, but %s %s no picture.", mid(fs, n), verb(fs, "gets", "get")),
			"They only read og:image, and this page sets twitter:image without it.")
		return
	}

	if fs := having(facts, unusable); len(fs) > 0 {
		f := fs[0]
		why := usableReason(f.card)
		headline := "the picture does not load"
		pr := f.card.ImageProbe
		if pr != nil && pr.Err == "" && pr.Resp != nil && pr.Resp.Status >= 200 && pr.Resp.Status <= 299 {
			headline = "apps cannot use the picture"
		}
		state := Problem
		if len(fs) == n {
			state = NoPicture
			say(state, "Your link works, but "+headline+".", fmt.Sprintf("%s names %s, but %s. Every app falls back to text.", f.card.ImageFrom, nameOf(f.card), why))
			return
		}
		detail := fmt.Sprintf("%s names %s, but %s.", f.card.ImageFrom, nameOf(f.card), why)
		if f.card.ImageFrom == "twitter:image" && len(fs) == 1 {
			detail += " X reads that tag first. Take it out and X uses og:image, like the other apps."
		}
		say(state, fmt.Sprintf("Your link works, but %s %s no picture.", mid(fs, n), verb(fs, "gets", "get")), detail)
		return
	}

	small := having(facts, tooFewPixels, cardType)
	if fs := having(facts, tooFewPixels); len(fs) > 0 {
		c := fs[0].card
		what := "too small"
		switch {
		case c.ImageWidth < rules.Limits.LargeMinWidth && c.ImageHeight >= rules.Limits.LargeMinHeight:
			what = "too narrow"
		case c.ImageWidth >= rules.Limits.LargeMinWidth:
			what = "too short"
		}
		say(Problem, fmt.Sprintf("Your link works, but the picture is %s to show large.", what),
			fmt.Sprintf("%s %s back to a small thumbnail and %s it to the red square. A large preview needs a picture shaped like the dashed box.",
				who(small, n), verb(small, "falls", "fall"), verb(small, "crops", "crop")))
		p.Plain = fmt.Sprintf("%s %s back to a small thumbnail and %s it to a square. A large preview needs a picture of about %d by %d.",
			who(small, n), verb(small, "falls", "fall"), verb(small, "crops", "crop"), rules.Limits.RecommendedWidth, rules.Limits.RecommendedHeight)
		return
	}
	if len(small) > 0 {
		card := rules.TwitterCard(m)
		now := fmt.Sprintf("This page says “%s”.", clip(card, 24))
		if card == "" {
			now = "This page does not set it."
		}
		say(Problem, fmt.Sprintf("Your link works, but %s %s the picture small.", mid(small, n), verb(small, "shows", "show")),
			"They wait for twitter:card to say “summary_large_image”. "+now)
		return
	}

	if fs := having(facts, cropped); len(fs) > 0 {
		f := factFor(fs, p.Views[0].Apps[0]) // the crop the drawing shows
		say(Problem, fmt.Sprintf("Your link works, but %s %s off the %s of the picture.", mid(fs, n), verb(fs, "cuts", "cut"), edges(f.card, f.app.Crop)),
			fmt.Sprintf("Only the part inside the red box is left, so %d%% of the picture is lost. Keep anything important inside it, or use a %d by %d picture.",
				percent(f.lost), rules.Limits.RecommendedWidth, rules.Limits.RecommendedHeight))
		p.Plain = fmt.Sprintf("%d%% of the picture is lost. Keep anything important near the middle, or use a %d by %d picture.",
			percent(f.lost), rules.Limits.RecommendedWidth, rules.Limits.RecommendedHeight)
		return
	}

	if f := factFor(facts, "facebook"); tooHeavy(f.card) {
		say(Problem, "Your link works, but the picture file is very large.",
			fmt.Sprintf("It is %s. Some apps skip pictures over %s, so people may see no picture at all. Save a smaller copy.", size(f.card.ImageProbe.Resp.Size), size(rules.Limits.ImageWarnBytes)))
		return
	}

	if m.Get("og:title") == "" && m.Title() == "" {
		say(Problem, "Your link works, but it has no title.", "Apps show the site address where the title should be.")
		return
	}
	title, _ := m.Lookup("og:title", "<title>")
	titleCut := cutBy(facts, func(a App) Line { return a.Title })
	if len([]rune(title)) > rules.Limits.TitleMax && len(titleCut) > 0 {
		say(Problem, fmt.Sprintf("Your link works, but %s %s the title short.", mid(titleCut, n), verb(titleCut, "cuts", "cut")),
			fmt.Sprintf("The title is %d characters long. Put the words that matter first, or shorten it to about %d.", len([]rune(title)), rules.Limits.TitleMax))
		return
	}

	if len(p.Changes) > 0 && !p.Optional {
		p.tagVerdict(r, say)
		return
	}

	descCut := cutBy(facts, func(a App) Line { return a.Desc })
	either := titleCut
	what := "title"
	if len(titleCut) == 0 {
		either, what = descCut, "description"
	}
	if len(either) > 0 {
		l := either[0].app.Title
		if what == "description" {
			l = either[0].app.Desc
		}
		say(Minor, fmt.Sprintf("Your link looks right, but %s %s the %s short.", mid(either, n), verb(either, "cuts", "cut"), what),
			fmt.Sprintf("No tag is wrong. About %d characters fit, so make sure the start makes sense on its own.", len([]rune(l.String()))-1))
		return
	}

	if fs := having(facts, unchecked); len(fs) > 0 {
		say(Minor, "The tags look right. The picture was not checked.", "It is on another server, and this check did not go online. Check the live page to measure it.")
		return
	}
	if r.Summary.Warn+r.Summary.Fail > 0 {
		say(Minor, "Your link looks right in all six apps.", "The list of checks below has something smaller to look at.")
		return
	}
	say(Good, "Nothing to fix. All six apps show your picture large.", "The title, description and picture all fit.")
}

// tagVerdict covers pages that look right here but have a tag that some app,
// or the next change to the page, will trip over.
func (p *Proof) tagVerdict(r *inspect.Result, say func(State, string, string)) {
	m := r.Meta
	required := 0
	for _, c := range p.Changes {
		if !c.Optional {
			required++
		}
	}
	if len(m.OGImages) > 0 && required == 1 {
		switch raw := m.OGImages[0].Raw; {
		case !absolute(raw):
			say(Problem, "Your link works, but the picture’s address is incomplete.",
				fmt.Sprintf("og:image says “%s”. Some apps only accept a full address that starts with https://.", clip(raw, 60)))
			return
		case strings.HasPrefix(raw, "http://") && len(p.Changes[0].Del) > 0 && strings.Contains(p.Changes[0].Del[0].Before, "og:image"):
			say(Problem, "Your link works, but the picture’s address is not secure.", "It starts with http://, and some apps refuse to load that.")
			return
		}
	}
	if required == 1 {
		for _, c := range p.Changes {
			if !c.Optional {
				say(Problem, "Your link works, but one tag needs a change.", strings.TrimSpace("The previews look right today. "+c.Note))
				return
			}
		}
	}
	say(Problem, fmt.Sprintf("Your link works, but %d tags need a change.", required), "The previews look right in this check. The tags below make sure every app reads them the same way.")
}

func cutBy(facts []fact, get func(App) Line) []fact {
	var out []fact
	for _, f := range facts {
		if get(f.app).Cut {
			out = append(out, f)
		}
	}
	return out
}

func nameOf(c rules.Card) string {
	if strings.HasPrefix(c.ImageURL, "data:") {
		return "a picture written into the page itself"
	}
	return fileName(c.ImageURL)
}
