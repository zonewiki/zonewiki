// What a render for strangers may hold (strangers.go): its tags, its
// attributes, and a style's rules and functions. What isn't here is left
// out: a tag's words stay, an attribute goes, and with an unknown function
// or rule the whole style does.

package render

import (
	"regexp"
	"strings"
)

// strangerWordSet: the words of lists, each once.
func strangerWordSet(lists ...string) map[string]bool {
	set := map[string]bool{}
	for _, l := range lists {
		for _, w := range strings.Fields(l) {
			set[w] = true
		}
	}
	return set
}

// strangerVoid: the tags that have no end. strangerInline: those a word
// may go on over; strangerLineTags: what a link's target may, besides.
// strangerLabelTags: those a heading keeps in the page's
// contents, as tocLabel's.
var (
	strangerVoid      = strangerWordSet(`area br col hr img input source track wbr`)
	strangerInline    = strangerWordSet(`a abbr b bdi bdo cite del em font i ins mark q s small span strike strong sub sup u wbr`)
	strangerLineTags  = strangerWordSet(`br code img`)
	strangerLabelTags = strangerWordSet(`code del em span strong`)
)

// strangerTags: HTML's for a text, its tables, pictures and films; the
// render's own box and frame (startTag, frame); SVG's shapes; MathML's.
var strangerTags = strangerWordSet(
	`a abbr address area article aside audio b bdi bdo big blockquote br caption center cite code col colgroup
	dd del details dfn div dl dt em figcaption figure font footer h1 h2 h3 h4 h5 h6 header hr i iframe img input
	ins kbd li main map mark nav ol p picture pre q rp rt ruby s samp section small source span strike strong sub
	summary sup table tbody td tfoot th thead time tr track tt u ul var video wbr`,
	`svg g path rect circle ellipse line polyline polygon text tspan textpath defs lineargradient radialgradient stop
	clippath mask pattern marker symbol use image`,
	`math mrow mi mn mo ms mtext mspace mfrac msqrt mroot msub msup msubsup munder mover munderover mtable mtr mtd
	mstyle mpadded mphantom semantics`)

// strangerAddress: the attributes that hold an address (address). Others
// that do in HTML (action, cite, data, background, ping …) are on no list.
var strangerAddress = strangerWordSet(`href src srcset poster xlink:href`)

// strangerPaint: the attributes whose value is read as a style's.
var strangerPaint = strangerWordSet(`style fill stroke clip-path mask marker-start marker-mid marker-end transform
	gradienttransform patterntransform`)

// strangerAttrs: the attributes that hold no address: HTML's, the render's
// (data-width: htmlFrame), SVG's.
var strangerAttrs = strangerWordSet(
	`class id title lang dir role alt width height align valign colspan rowspan span scope headers start reversed type
	value open datetime download controls loop muted kind srclang label sizes media shape coords border cellpadding
	cellspacing bgcolor color face size nowrap hidden name data-width`,
	`viewbox preserveaspectratio xmlns version x y x1 y1 x2 y2 cx cy r rx ry fx fy dx dy d points offset orient
	fill-opacity fill-rule clip-rule opacity stop-color stop-opacity stroke-width stroke-linecap stroke-linejoin
	stroke-dasharray stroke-dashoffset stroke-miterlimit stroke-opacity font-family font-size font-weight font-style
	letter-spacing text-anchor text-decoration dominant-baseline textlength lengthadjust startoffset gradientunits
	spreadmethod patternunits patterncontentunits clippathunits maskunits markerwidth markerheight markerunits refx refy
	vector-effect display visibility mathvariant displaystyle stretchy`)

// strangerRules, strangerFunctions: the @rules and the functions a style
// may have beside url(), whose address is asked for: none of them loads
// anything.
var (
	strangerRules     = strangerWordSet(`media supports keyframes -webkit-keyframes container layer`)
	strangerFunctions = strangerWordSet(`rgb rgba hsl hsla hwb lab lch oklab oklch color color-mix light-dark calc min max clamp
	var env linear-gradient radial-gradient conic-gradient repeating-linear-gradient repeating-radial-gradient
	repeating-conic-gradient translate translatex translatey translatez translate3d rotate rotatex rotatey rotatez rotate3d
	scale scalex scaley scalez scale3d skew skewx skewy matrix matrix3d perspective cubic-bezier steps linear blur brightness
	contrast drop-shadow grayscale hue-rotate invert opacity saturate sepia minmax repeat fit-content polygon circle
	ellipse inset counter counters not is where has nth-child nth-last-child nth-of-type nth-last-of-type lang dir`)
)

var (
	// texCommentRE, diagramUnseenRE: what a drawing doesn't show of its
	// source: comments, and the lines that give a diagram's parts targets.
	texCommentRE    = regexp.MustCompile(`(^|[^\\])%[^\n]*`)
	diagramUnseenRE = regexp.MustCompile(`(?im)^[ \t]*(?:%%(?:[^{\n][^\n]*)?|click[ \t][^\n]*|links?[ \t][^\n]*[:"][^\n]*)$`)

	cssCommentRE  = regexp.MustCompile(`(?s)/\*.*?(?:\*/|$)`)
	cssURLRE      = regexp.MustCompile(`(?i)url\([ \t\r\n\f]*(?:"([^"\n]*)"|'([^'\n]*)'|([^"'()\s]*))[ \t\r\n\f]*\)`)
	cssPartRE     = regexp.MustCompile(`^#[\pL\pN_:.-]+$`) // a part of the page, by its id
	cssRuleRE     = regexp.MustCompile(`@([A-Za-z0-9_-]*)`)
	cssFunctionRE = regexp.MustCompile(`([A-Za-z0-9_-]+)\(`)
)

// css: a style as strangers get it, without comments, each url() asked for
// (Load; "none" for one that may not be loaded, "#part" kept); ok false:
// it holds what the lists don't, an escape or an attribute's selector,
// which could spell or name an address, or a name in its words.
func (w *strangerWalk) css(style string) (string, bool) {
	style = cssCommentRE.ReplaceAllString(style, " ")
	var out, rest strings.Builder // rest: out but its url()s
	at := 0
	for _, m := range cssURLRE.FindAllStringSubmatchIndex(style, -1) {
		between := style[at:m[0]]
		at = m[1]
		rest.WriteString(between + " none ")
		out.WriteString(between + w.cssURL(style, m))
	}
	out.WriteString(style[at:])
	rest.WriteString(style[at:])
	left := rest.String()
	if strings.ContainsAny(left, `\[`) || w.Words(left) != left {
		return "", false
	}
	for _, m := range cssRuleRE.FindAllStringSubmatch(left, -1) {
		if !strangerRules[strings.ToLower(m[1])] {
			return "", false
		}
	}
	for _, m := range cssFunctionRE.FindAllStringSubmatch(left, -1) {
		if !strangerFunctions[strings.ToLower(m[1])] {
			return "", false
		}
	}
	return out.String(), true
}

// cssURL: the url() that cssURLRE matched at m in style, as strangers get
// it. One that starts within a string ('url("#') is none to a browser, and
// its target is then whatever follows, up to the next quote: rules that css
// hasn't asked about. So only what can't end a string is kept.
func (w *strangerWalk) cssURL(style string, m []int) string {
	target := ""
	for g := 2; g < len(m); g += 2 {
		if m[g] >= 0 {
			target = style[m[g]:m[g+1]]
		}
	}
	if strings.ContainsAny(target, `\<`) {
		return "none"
	}
	if strings.HasPrefix(target, "#") {
		if cssPartRE.MatchString(target) && w.Words(target) == target {
			return `url("` + target + `")`
		}
		return "none"
	}
	addr, ok := w.Load(target)
	if !ok || strings.ContainsAny(addr, "\"'\\\n<") {
		return "none"
	}
	return `url("` + addr + `")`
}
