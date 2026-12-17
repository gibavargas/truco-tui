package chatguard

import (
	"strings"
	"unicode"
)

var blockedLinkPrefixes = []string{
	"http://",
	"https://",
	"ftp://",
	"www.",
	"discord.gg/",
	"discord.com/invite",
	"t.me/",
	"wa.me/",
	"bit.ly/",
	"tinyurl.com/",
}

var blockedTLDs = map[string]struct{}{
	"com":    {},
	"net":    {},
	"org":    {},
	"br":     {},
	"io":     {},
	"gg":     {},
	"me":     {},
	"ly":     {},
	"xyz":    {},
	"ru":     {},
	"cn":     {},
	"app":    {},
	"dev":    {},
	"site":   {},
	"online": {},
	"bet":    {},
	"casino": {},
	"info":   {},
	"co":     {},
	"tv":     {},
	"cc":     {},
}

var abusiveWords = map[string]struct{}{
	// PT-BR profanity / slurs / heavy insults
	"porra":      {},
	"caralho":    {},
	"krl":        {},
	"puta":       {},
	"putaria":    {},
	"putinha":    {},
	"puto":       {},
	"arrombado":  {},
	"arrombada":  {},
	"foda":       {},
	"foder":      {},
	"fodase":     {},
	"fodido":     {},
	"fodida":     {},
	"fudido":     {},
	"fudida":     {},
	"fuder":      {},
	"cuzao":      {},
	"cuzinho":    {},
	"bostinha":   {},
	"merda":      {},
	"bosta":      {},
	"buceta":     {},
	"xoxota":     {},
	"piroca":     {},
	"cacete":     {},
	"desgraca":   {},
	"desgracado": {},
	"desgracada": {},
	"corno":      {},
	"corna":      {},
	"otario":     {},
	"otaria":     {},
	"vagabundo":  {},
	"vagabunda":  {},
	"babaca":     {},
	"imbecil":    {},
	"idiota":     {},
	"viado":      {},
	"bicha":      {},
	"macaco":     {},
	"preto":      {},
	"crioulo":    {},
	"retardado":  {},
	"retardada":  {},
	"pau":        {},
	"rola":       {},
	"siririca":   {},
	"punheta":    {},
	"piranha":    {},
	"escroto":    {},
	"escrota":    {},
	"fdp":        {},
	"vsf":        {},
	"tnc":        {},
	"vtnc":       {},
	"pqp":        {},
	"kct":        {},

	// EN profanity / slurs / heavy insults
	"fuck":         {},
	"fucking":      {},
	"fucker":       {},
	"motherfucker": {},
	"shit":         {},
	"bullshit":     {},
	"bitch":        {},
	"bitches":      {},
	"asshole":      {},
	"bastard":      {},
	"dick":         {},
	"cock":         {},
	"pussy":        {},
	"cunt":         {},
	"whore":        {},
	"slut":         {},
	"faggot":       {},
	"fag":          {},
	"nigger":       {},
	"nigga":        {},
	"retard":       {},
	"retarded":     {},
	"kys":          {},
	"stfu":         {},
	"gtfo":         {},
}

var abusiveWordsCollapsed = map[string]struct{}{}

func init() {
	delete(abusiveWords, "preto")
	delete(abusiveWords, "pau")
	for w := range abusiveWords {
		c := collapseRepeats(w)
		if c == "niger" {
			continue
		}
		abusiveWordsCollapsed[c] = struct{}{}
	}
}

var abusivePhrases = []string{
	"vai se foder",
	"vai se fuder",
	"vai tomar no cu",
	"tomar no cu",
	"pau no cu",
	"filho da puta",
	"filha da puta",
	"vai pra puta que pariu",
	"puta que pariu",
	"se mata",
	"te matar",
	"vou te matar",
	"kill yourself",
	"go die",
	"suck my dick",
	"eat shit",
}

func foldRune(r rune) rune {
	switch unicode.ToLower(r) {
	case 'á', 'à', 'â', 'ã', 'ä', 'å':
		return 'a'
	case 'é', 'è', 'ê', 'ë':
		return 'e'
	case 'í', 'ì', 'î', 'ï':
		return 'i'
	case 'ó', 'ò', 'ô', 'õ', 'ö':
		return 'o'
	case 'ú', 'ù', 'û', 'ü':
		return 'u'
	case 'ç':
		return 'c'
	case 'ñ':
		return 'n'
	case 'ý', 'ÿ':
		return 'y'
	default:
		return unicode.ToLower(r)
	}
}

func foldText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		b.WriteRune(foldRune(r))
	}
	return b.String()
}

func mapLeet(r rune) rune {
	switch r {
	case '@', '4':
		return 'a'
	case '3':
		return 'e'
	case '1', '!':
		return 'i'
	case '0':
		return 'o'
	case '$', '5':
		return 's'
	case '7':
		return 't'
	default:
		return r
	}
}

func normalizeForModeration(s string) string {
	folded := foldText(s)
	var b strings.Builder
	b.Grow(len(folded))
	for _, r := range folded {
		b.WriteRune(mapLeet(r))
	}
	return b.String()
}

func isDomainLabelRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-'
}

func isAlphaRune(r rune) bool {
	return r >= 'a' && r <= 'z'
}

func containsBlockedLink(s string) bool {
	lower := foldText(s)
	for _, prefix := range blockedLinkPrefixes {
		if idx := strings.Index(lower, prefix); idx >= 0 {
			if idx == 0 || !isDomainLabelRune(rune(lower[idx-1])) {
				return true
			}
		}
	}

	// Detect <domain>.<tld> patterns without matching ordinary punctuation like "boa.jogada"
	n := len(lower)
	for i := 0; i < n; i++ {
		if lower[i] != '.' {
			continue
		}
		if i == 0 || i+1 >= n {
			continue
		}
		// Check left label (>= 2 chars, alphanumeric/hyphen, starts/ends alphanumeric)
		l := i - 1
		for l >= 0 && isDomainLabelRune(rune(lower[l])) {
			l--
		}
		left := lower[l+1 : i]
		if len(left) < 2 {
			continue
		}
		if left[0] == '-' || left[len(left)-1] == '-' {
			continue
		}
		// Check right TLD label
		r := i + 1
		for r < n && isAlphaRune(rune(lower[r])) {
			r++
		}
		tld := lower[i+1 : r]
		if _, ok := blockedTLDs[tld]; !ok {
			continue
		}
		// Ensure boundary after TLD (either end, whitespace, '/', '?', '#', ':', or punctuation)
		if r < n && (isDomainLabelRune(rune(lower[r])) || lower[r] == '_') {
			continue
		}
		// Require either a path/port/query after TLD, or no space before dot and left has >=2 letters,
		// and also handle compound TLDs like .com.br.
		if r < n && lower[r] == '.' {
			r2 := r + 1
			for r2 < n && isAlphaRune(rune(lower[r2])) {
				r2++
			}
			subTLD := lower[r+1 : r2]
			if _, ok := blockedTLDs[subTLD]; ok && (r2 == n || !isDomainLabelRune(rune(lower[r2]))) {
				return true
			}
		}
		// Single dot: must look like a real host (e.g. "site.com", "bit.ly", "jogo.com/abc")
		// Note: left is already immediately before '.', and tld is in curated list.
		// To avoid matching typos like "ok.co" only if really short? "t.me" is handled via prefix,
		// and all blockedTLDs are well-known TLDs not used as ordinary Portuguese words.
		return true
	}
	return false
}

func collapseRepeats(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	var prev rune
	for _, r := range s {
		if r != prev {
			b.WriteRune(r)
			prev = r
		}
	}
	return b.String()
}

func tokenizeWords(s string) []string {
	var tokens []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return tokens
}

func containsAbusiveLanguage(s string) bool {
	norm := normalizeForModeration(s)
	tokens := tokenizeWords(norm)
	for _, tok := range tokens {
		if _, bad := abusiveWords[tok]; bad {
			return true
		}
		collapsed := collapseRepeats(tok)
		if _, bad := abusiveWords[collapsed]; bad {
			return true
		}
		if _, bad := abusiveWordsCollapsed[collapsed]; bad {
			return true
		}
	}

	// Phrase matching over space-joined normalized tokens and repeat-collapsed tokens
	joined := strings.Join(tokens, " ")
	collapsedTokens := make([]string, len(tokens))
	for i, tok := range tokens {
		collapsedTokens[i] = collapseRepeats(tok)
	}
	joinedCollapsed := strings.Join(collapsedTokens, " ")

	for _, phrase := range abusivePhrases {
		if containsPhrase(joined, phrase) || containsPhrase(joinedCollapsed, phrase) {
			return true
		}
	}
	return false
}

func containsPhrase(haystack, phrase string) bool {
	idx := strings.Index(haystack, phrase)
	if idx < 0 {
		return false
	}
	if idx > 0 && haystack[idx-1] != ' ' {
		return false
	}
	end := idx + len(phrase)
	if end < len(haystack) && haystack[end] != ' ' {
		return false
	}
	return true
}
