package rules

// This file is the single source of truth for every number cropmark checks
// against. Platforms change their unfurlers without notice and most never
// publish limits, so treat everything here as commonly cited guidance, not
// an official spec. Each value says where it comes from; values marked
// HEURISTIC are cropmark's own judgement and are deliberately conservative.

// Limits holds the thresholds used by the checks.
var Limits = struct {
	// TitleMax: X's card markup reference has listed 70 characters for
	// twitter:title, and most unfurlers truncate at or before that point.
	TitleMax int
	// DescriptionMax: X's card markup reference has listed 200 characters
	// for twitter:description. Several apps show far less (often one or two
	// lines); see Platform.DescChars.
	DescriptionMax int

	// ImageMinWidth/Height: Facebook's sharing guidance gives 200x200 as the
	// smallest image it will use at all.
	ImageMinWidth, ImageMinHeight int
	// LargeMinWidth/Height: Facebook's sharing guidance says images below
	// 600x315 are shown as a small thumbnail instead of a large card.
	LargeMinWidth, LargeMinHeight int
	// RecommendedWidth/Height: 1200x630 is the commonly recommended size
	// for a large card that is sharp on high-density screens.
	RecommendedWidth, RecommendedHeight int
	// ImageMaxDimension: X's card reference has listed 4096x4096 as the
	// largest summary_large_image it accepts.
	ImageMaxDimension int

	// LargeAspect is the commonly cited large-card ratio (1.91:1, e.g.
	// 1200x630). X crops to roughly 2:1.
	LargeAspect float64
	// AspectTolerance: HEURISTIC. +/-0.15 accepts everything from about
	// 1.76:1 to 2.06:1, which covers both 1.91:1 and 2:1 crops without a
	// visible loss.
	AspectTolerance float64
	// SummaryAspectTolerance: HEURISTIC. The small "summary" card is square;
	// this is how far from 1:1 an image can be before the crop is obvious.
	SummaryAspectTolerance float64

	// ImageWarnBytes: X's card reference lists 5 MB as the image limit and
	// 5 MB is also widely cited for LinkedIn. Interpreted as MiB.
	ImageWarnBytes int64
	// ImageFailBytes: 8 MB is the limit commonly cited for Facebook, the
	// most permissive of the major platforms. Interpreted as MiB.
	ImageFailBytes int64

	// MaxRedirectsQuiet: HEURISTIC. One hop (http->https or apex->www) is
	// normal; longer chains slow scrapers and some give up early.
	MaxRedirectsQuiet int
}{
	TitleMax:               70,
	DescriptionMax:         200,
	ImageMinWidth:          200,
	ImageMinHeight:         200,
	LargeMinWidth:          600,
	LargeMinHeight:         315,
	RecommendedWidth:       1200,
	RecommendedHeight:      630,
	ImageMaxDimension:      4096,
	LargeAspect:            1.91,
	AspectTolerance:        0.15,
	SummaryAspectTolerance: 0.2,
	ImageWarnBytes:         5 << 20,
	ImageFailBytes:         8 << 20,
	MaxRedirectsQuiet:      1,
}

// TwitterCardTypes are the values X documents for twitter:card.
var TwitterCardTypes = []string{"summary", "summary_large_image", "app", "player"}

// SupportedImageFormats are formats the major unfurlers are commonly
// reported to render. X's card reference names JPG, PNG, WEBP and GIF.
var SupportedImageFormats = []string{"png", "jpeg", "gif", "webp"}

// SingleValued are keys where a second, different value is a conflict.
// og:image and friends are arrays in the Open Graph protocol and are not
// listed.
var SingleValued = []string{
	"og:title", "og:description", "og:type", "og:url", "og:site_name", "og:locale",
	"twitter:card", "twitter:title", "twitter:description", "twitter:site", "twitter:creator",
}

// Layout is the shape of one kind of card: how many lines of text it keeps
// and what it does to the picture. All values are HEURISTIC, taken from
// commonly observed cards, and apps change them without notice.
type Layout struct {
	TitleLines int
	DescLines  int
	// Aspect is the width:height the picture is cropped to, around its
	// centre. Zero means the whole picture is shown.
	Aspect float64
}

// Every app in the list crops its small thumbnail to about a square.
const thumbAspect = 1

// Platform describes how one app is commonly observed to build a link
// preview. Fallback chains list the keys tried in order; "<title>" and
// "<description>" are the HTML title and meta description.
//
// Character counts are HEURISTIC: apps truncate by rendered width, not by
// characters, so these approximate a typical desktop/phone layout.
type Platform struct {
	ID    string
	Name  string // label shown in reports; text only, no brand assets
	Short string // label where space is tight, and in sentences
	Title []string
	Desc  []string
	Image []string
	Site  []string

	ShowsDescription bool
	TitleChars       int // HEURISTIC, see above
	DescChars        int // HEURISTIC, see above

	// LargeImage decides between a full-width image and a thumbnail. The
	// rules here follow commonly observed behaviour.
	LargeImage func(c Card) bool

	// Large and Small describe the two card layouts. See Layout.
	Large, Small Layout

	UsesThemeColor bool // accent colour from <meta name="theme-color">
	UsesIcon       bool // falls back to the site icon when there is no image

	Note string
}

func largeIfBigEnough(c Card) bool {
	return c.ImageWidth >= Limits.LargeMinWidth && c.ImageHeight >= Limits.LargeMinHeight
}

// largeIfCardSaysSo: X (and Discord, by common observation) only use the
// big layout when twitter:card is summary_large_image.
func largeIfCardSaysSo(c Card) bool { return c.TwitterCard == "summary_large_image" }

// Platforms are rendered in this order.
var Platforms = []Platform{
	{
		ID: "imessage", Name: "iMessage-style", Short: "iMessage",
		Title: []string{"og:title", "<title>"},
		Image: []string{"og:image", "twitter:image"},
		Site:  []string{"og:site_name"},
		// Messages shows the title and domain under the image, no description.
		ShowsDescription: false, TitleChars: 80,
		Large:      Layout{TitleLines: 2},
		Small:      Layout{TitleLines: 2, Aspect: thumbAspect},
		LargeImage: largeIfBigEnough, UsesIcon: true,
		Note: "Title and domain only. Falls back to the site icon when there is no usable image.",
	},
	{
		ID: "x", Name: "X / Twitter", Short: "X",
		Title: []string{"twitter:title", "og:title"},
		Desc:  []string{"twitter:description", "og:description"},
		Image: []string{"twitter:image", "og:image"},
		Site:  []string{"twitter:site", "og:site_name"},
		// With a large image, X lays the title over the picture on one line
		// and drops the description.
		ShowsDescription: true, TitleChars: 70, DescChars: 200,
		Large:      Layout{TitleLines: 1, Aspect: 2},
		Small:      Layout{TitleLines: 1, DescLines: 2, Aspect: thumbAspect},
		LargeImage: largeIfCardSaysSo,
		Note:       "Large image only with twitter:card=summary_large_image. Falls back to og:* when twitter:* is missing.",
	},
	{
		ID: "linkedin", Name: "LinkedIn", Short: "LinkedIn",
		Title: []string{"og:title", "<title>"},
		Image: []string{"og:image"},
		Site:  []string{"og:site_name"},
		// The feed shows title and domain; the description is rarely visible.
		ShowsDescription: false, TitleChars: 100,
		Large:      Layout{TitleLines: 2, Aspect: 1.91},
		Small:      Layout{TitleLines: 2, Aspect: thumbAspect},
		LargeImage: largeIfBigEnough,
		Note:       "Reads og:* tags. LinkedIn caches previews; use its Post Inspector to refresh.",
	},
	{
		ID: "slack", Name: "Slack", Short: "Slack",
		Title: []string{"og:title", "twitter:title", "<title>"},
		Desc:  []string{"og:description", "twitter:description", "<description>"},
		Image: []string{"og:image", "twitter:image"},
		Site:  []string{"og:site_name"},
		// Slack clamps long descriptions to a few lines.
		ShowsDescription: true, TitleChars: 100, DescChars: 300,
		Large:      Layout{TitleLines: 2, DescLines: 5},
		Small:      Layout{TitleLines: 2, DescLines: 5, Aspect: thumbAspect},
		LargeImage: largeIfBigEnough, UsesIcon: true,
		Note: "Prefers oEmbed when available, then preview meta tags.",
	},
	{
		ID: "discord", Name: "Discord", Short: "Discord",
		Title: []string{"og:title", "twitter:title", "<title>"},
		Desc:  []string{"og:description", "twitter:description", "<description>"},
		Image: []string{"og:image", "twitter:image"},
		Site:  []string{"og:site_name"},
		// Embeds show a few lines of description.
		ShowsDescription: true, TitleChars: 100, DescChars: 350,
		Large:      Layout{TitleLines: 2, DescLines: 6},
		Small:      Layout{TitleLines: 2, DescLines: 6, Aspect: thumbAspect},
		LargeImage: largeIfCardSaysSo, UsesThemeColor: true,
		Note: "Uses theme-color for the embed accent. Large image with twitter:card=summary_large_image, thumbnail otherwise.",
	},
	{
		ID: "facebook", Name: "Facebook", Short: "Facebook",
		Title: []string{"og:title", "<title>"},
		Desc:  []string{"og:description", "<description>"},
		Image: []string{"og:image"},
		Site:  []string{"og:site_name"},
		// Facebook usually shows one line of description, if any.
		ShowsDescription: true, TitleChars: 88, DescChars: 110,
		Large:      Layout{TitleLines: 2, DescLines: 2, Aspect: 1.91},
		Small:      Layout{TitleLines: 2, DescLines: 2, Aspect: thumbAspect},
		LargeImage: largeIfBigEnough,
		Note:       "Reads og:* tags. Use the Sharing Debugger to refresh a cached preview.",
	},
}
