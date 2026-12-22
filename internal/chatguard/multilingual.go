package chatguard

import (
	"embed"
	"io/fs"
	"path"
	"strings"
	"sync"
	"unicode"

	goaway "github.com/TwiN/go-away"
	"golang.org/x/text/unicode/norm"
)

//go:embed third_party/ldnoobw/lists/*.txt
var ldnoobwFS embed.FS

// multilingualFalsePositives excludes benign everyday words, game terms,
// proper names, and non-abusive identity terms that appear in upstream
// community image-search blocklists (LDNOOBW) or collide across languages.
var multilingualFalsePositives = map[string]struct{}{
	// Truco / Portuguese everyday terms
	"pau":              {},
	"paus":             {},
	"preto":            {},
	"preta":            {},
	"negro":            {},
	"negra":            {},
	"fica":             {}, // "fica tranquilo"
	"topa":             {}, // "topa?"
	"monta":            {},
	"pano":             {},
	"porco":            {},
	"pompa":            {},
	"cerveja":          {},
	"aranha":           {},
	"amador":           {},
	"comer":            {},
	"saco":             {},
	"torneira":         {},
	"frango assado":    {},
	"passar um cheque": {},
	"bumbum":           {},
	"burro":            {},
	"inferno":          {},
	"gol":              {},
	"pele":             {},
	"pipi":             {},
	"mama":             {},
	"aborto":           {},
	"camisinha":        {},

	// Spanish / French / German / Italian / English everyday words that collide across lists
	"con":          {}, // ES/IT "with"
	"del":          {}, // ES/IT "of the"
	"nicht":        {}, // DE "not"
	"bitte":        {}, // DE "please"
	"bite":         {}, // EN "bite"
	"am":           {}, // EN "am"
	"fan":          {}, // EN "fan"
	"pot":          {}, // EN "pot"
	"stake":        {}, // EN Truco "stake"
	"martillo":     {}, // ES "hammer"
	"trio":         {}, // ES/EN/PT "trio"
	"asno":         {}, // ES "donkey"
	"infierno":     {}, // ES "hell"
	"drogas":       {}, // ES/PT "drugs"
	"orina":        {}, // ES "urine"
	"pesce":        {}, // IT "fish"
	"sega":         {}, // SEGA
	"anita":        {}, // given name
	"johny":        {}, // given name
	"franc":        {}, // currency / name
	"olla":         {}, // ES "pot"
	"mutta":        {}, // FI "but"
	"panna":        {}, // IT "cream"
	"jajko":        {}, // PL "egg"
	"satan":        {}, // generic
	"nackt":        {}, // DE "naked"
	"naakt":        {}, // NL "naked"
	"sex":          {}, // generic / neutral
	"sexo":         {}, // generic / neutral
	"sm":           {}, // short abbreviation
	"xx":           {}, // short abbreviation
	"3p":           {}, // short abbreviation
	"bbw":          {}, // non-abusive tag
	"hol":          {},
	"gat":          {},
	"aso":          {},
	"mof":          {},
	"balen":        {},
	"beurt":        {},
	"griet":        {},
	"kanen":        {},
	"knor":         {},
	"matje":        {},
	"muts":         {},
	"paal":         {},
	"palen":        {},
	"poot":         {},
	"watje":        {},
	"folle":        {},
	"gerbe":        {},
	"meuf":         {},
	"biga":         {},
	"casci":        {},
	"loffa":        {},
	"mona":         {},
	"mussa":        {},
	"palle":        {},
	"balle":        {},
	"cozza":        {},
	"fava":         {},
	"bonze":        {},
	"ische":        {},
	"kimme":        {},
	"mufti":        {},
	"popel":        {},
	"marha":        {},
	"pofa":         {},
	"tusan":        {},
	"hitto":        {},
	"piru":         {},
	"reika":        {},
	"byk":          {},
	"class":        {},
	"pass":         {},
	"computador":   {},
	"disputa":      {},
	"reputacao":    {},
	"deputado":     {},
	"massa":        {},
	"assassin":     {},
	"cocktail":     {},
	"canal":        {},
	"escudo":       {},

	// Neutral LGBTQ+ / identity terms (never treat identity words as abuse)
	"heterosexual": {},
	"homosexual":   {},
	"bissexual":    {},
	"bisexual":     {},
	"lesbica":      {},
	"lésbica":      {},
	"lesbian":      {},
	"gay":          {},
	"homem gay":    {},
	"queer":        {},
	"transgender":  {},

	// Benign / ambiguous CJK image-search tags from Shutterstock's list
	"九游": {},
	"人妻": {},
	"女装": {},
	"嫌い": {},
	"支配": {},
	"人種": {},
	"巨乳": {},
	"脱衣": {},
	"乳房": {},
	"乳头": {},
}

// diacriticSensitiveFolded contains ASCII-folded forms that collide with
// everyday words; upstream entries whose folded form is here are only matched
// when written with their original diacritics (e.g., "pédé", "göt", "piča").
var diacriticSensitiveFolded = map[string]struct{}{
	"pica":  {}, // cs: piča
	"pede":  {}, // fr: pédé
	"peter": {}, // fr: péter
	"got":   {}, // tr: göt
	"ami":   {}, // tr: amı
	"hard":  {}, // sv: hård
	"sas":   {}, // sv: sås
	"bur":   {}, // hu: búr
	"kur":   {}, // hu: kúr
	"pok":   {}, // sv: pök
	"rov":   {}, // sv/da: röv/røv
}

// nonSpacedScriptLangs are languages whose writing systems do not routinely
// separate words with spaces, so multi-rune entries are matched as substrings.
var nonSpacedScriptLangs = map[string]bool{
	"zh": true,
	"ja": true,
	"th": true,
}

// confusableToLatin maps common Cyrillic and Greek homoglyphs used to evade
// Latin profanity filters back to their ASCII lookalikes.
var confusableToLatin = map[rune]rune{
	// Cyrillic
	'а': 'a', 'е': 'e', 'ё': 'e', 'о': 'o', 'р': 'p', 'с': 'c',
	'у': 'y', 'х': 'x', 'і': 'i', 'ї': 'i', 'ј': 'j', 'ѕ': 's',
	'к': 'k', 'м': 'm', 'т': 't', 'в': 'b', 'н': 'h', 'ԁ': 'd',
	'ԛ': 'q', 'ԝ': 'w',
	// Greek
	'α': 'a', 'β': 'b', 'ε': 'e', 'η': 'n', 'ι': 'i', 'κ': 'k',
	'μ': 'm', 'ν': 'v', 'ο': 'o', 'ρ': 'p', 'τ': 't', 'υ': 'u',
	'χ': 'x',
}

// nonRussianCyrillicConfusables are Cyrillic runes not part of standard Russian
// orthography that are frequently abused in Latin homoglyph spoofing (e.g., "аѕѕ").
var nonRussianCyrillicConfusables = map[rune]bool{
	'і': true, 'ї': true, 'ј': true, 'ѕ': true, 'ԁ': true, 'ԛ': true, 'ԝ': true,
}

type multilingualModerator struct {
	exactWords      map[string]struct{} // native-script lowercase words
	foldedWords     map[string]struct{} // Latin diacritic-folded words
	collapsedWords  map[string]struct{} // repeat-collapsed words (native & folded)
	exactPhrases    []string            // multi-word phrases (native lowercase)
	foldedPhrases   []string            // multi-word phrases (Latin diacritic-folded)
	substrings      []string            // CJK/Thai multi-rune entries (>= 2 runes)
	goAwayDetector  *goaway.ProfanityDetector
	loadedLanguages int
	loadedTerms     int
}

var (
	mlOnce sync.Once
	mlMod  *multilingualModerator
)

func getMultilingualModerator() *multilingualModerator {
	mlOnce.Do(func() {
		mlMod = buildMultilingualModerator()
	})
	return mlMod
}

// MultilingualCoverage reports how many languages and normalized terms are
// loaded by the embedded multilingual moderation engine.
func MultilingualCoverage() (languages int, terms int) {
	m := getMultilingualModerator()
	return m.loadedLanguages, m.loadedTerms
}

func buildMultilingualModerator() *multilingualModerator {
	m := &multilingualModerator{
		exactWords:     make(map[string]struct{}, 2048),
		foldedWords:    make(map[string]struct{}, 2048),
		collapsedWords: make(map[string]struct{}, 2048),
	}

	seenExactPhrases := make(map[string]struct{}, 512)
	seenFoldedPhrases := make(map[string]struct{}, 512)
	seenSubstrings := make(map[string]struct{}, 512)

	addPhrase := func(dst *[]string, seen map[string]struct{}, phrase string) {
		if phrase == "" {
			return
		}
		if _, skip := multilingualFalsePositives[phrase]; skip {
			return
		}
		if _, exists := seen[phrase]; exists {
			return
		}
		seen[phrase] = struct{}{}
		*dst = append(*dst, phrase)
	}

	entries, err := fs.ReadDir(ldnoobwFS, "third_party/ldnoobw/lists")
	if err == nil {
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".txt") {
				continue
			}
			lang := strings.TrimSuffix(entry.Name(), ".txt")
			raw, readErr := ldnoobwFS.ReadFile(path.Join("third_party/ldnoobw/lists", entry.Name()))
			if readErr != nil {
				continue
			}
			m.loadedLanguages++
			nonSpaced := nonSpacedScriptLangs[lang]
			for _, line := range strings.Split(string(raw), "\n") {
				term := strings.TrimSpace(line)
				if term == "" {
					continue
				}
				term = strings.ToLower(norm.NFKC.String(term))
				if _, skip := multilingualFalsePositives[term]; skip {
					continue
				}
				foldedTerm := foldLatinExtended(term)
				if _, sensitive := diacriticSensitiveFolded[foldedTerm]; !sensitive {
					if _, skip := multilingualFalsePositives[foldedTerm]; skip {
						continue
					}
				}

				if nonSpaced && containsNonSpacedScript(term) {
					compact := removeSpaces(term)
					if len([]rune(compact)) < 2 || !containsLetter(compact) {
						continue
					}
					if _, skip := multilingualFalsePositives[compact]; skip {
						continue
					}
					if _, exists := seenSubstrings[compact]; !exists {
						seenSubstrings[compact] = struct{}{}
						m.substrings = append(m.substrings, compact)
						m.loadedTerms++
					}
					continue
				}

				toks := tokenizeUnicodeWords(term)
				if len(toks) == 0 {
					continue
				}
				if len(toks) == 1 {
					tok := toks[0]
					if !containsLetter(tok) {
						continue
					}
					if _, skip := multilingualFalsePositives[tok]; skip {
						continue
					}
					foldedTok := foldLatinExtended(tok)
					_, sensitive := diacriticSensitiveFolded[foldedTok]
					if !sensitive {
						if _, skip := multilingualFalsePositives[foldedTok]; skip {
							continue
						}
					}
					// Skip plain ASCII form when diacritic-sensitive (e.g. "pica" without "č").
					if sensitive && tok == foldedTok {
						continue
					}
					m.exactWords[tok] = struct{}{}
					m.loadedTerms++

					if !sensitive {
						m.foldedWords[foldedTok] = struct{}{}
						if len([]rune(foldedTok)) >= 4 {
							c := collapseRepeats(foldedTok)
							if c != "niger" {
								if _, skip := multilingualFalsePositives[c]; !skip {
									m.collapsedWords[c] = struct{}{}
								}
							}
						}
					}
					if len([]rune(tok)) >= 4 {
						c := collapseRepeats(tok)
						if c != "niger" && (!sensitive || c != foldedTok) {
							if _, skip := multilingualFalsePositives[c]; !skip {
								m.collapsedWords[c] = struct{}{}
							}
						}
					}
				} else {
					exactPhrase := strings.Join(toks, " ")
					if !containsLetter(exactPhrase) {
						continue
					}
					addPhrase(&m.exactPhrases, seenExactPhrases, exactPhrase)
					foldedToks := make([]string, len(toks))
					for i, tk := range toks {
						foldedToks[i] = foldLatinExtended(tk)
					}
					foldedPhrase := strings.Join(foldedToks, " ")
					if foldedPhrase != exactPhrase {
						addPhrase(&m.foldedPhrases, seenFoldedPhrases, foldedPhrase)
					}
					m.loadedTerms++
				}
			}
		}
	}

	// Supplement native-script Russian (Cyrillic) and Hindi (Devanagari) severe
	// terms where upstream LDNOOBW primarily lists romanized transliterations.
	for _, nativeWord := range []string{
		// Russian (Cyrillic)
		"блять", "блядь", "сука", "хуй", "пизда", "ебать", "нахуй", "пидорас", "мудак", "долбоеб", "долбоёб",
		// Hindi (Devanagari)
		"बहनचोद", "मादरचोद", "चूतिया", "भोसड़ीके", "रंडी", "हरामी",
	} {
		w := strings.ToLower(norm.NFKC.String(nativeWord))
		m.exactWords[w] = struct{}{}
		if len([]rune(w)) >= 4 {
			m.collapsedWords[collapseRepeats(w)] = struct{}{}
		}
		m.loadedTerms++
	}

	// Build TwiN/go-away detector for obfuscated ASCII/Latin leetspeak & special-char abuse.
	// We use exact-word mode plus curated false-positives so benign Portuguese/Truco/Spanish
	// words never trigger Scunthorpe false positives (e.g., "computador", "disputa", "class").
	profanities := make([]string, 0, len(goaway.DefaultProfanities)+len(abusiveWords))
	seenGoAway := make(map[string]struct{}, len(goaway.DefaultProfanities)+len(abusiveWords))
	addGoAway := func(w string) {
		w = strings.ToLower(strings.TrimSpace(w))
		if len(w) < 4 {
			return
		}
		if !isPureASCIIAlpha(w) {
			return
		}
		if _, skip := multilingualFalsePositives[w]; skip {
			return
		}
		if _, dup := seenGoAway[w]; dup {
			return
		}
		seenGoAway[w] = struct{}{}
		profanities = append(profanities, w)
	}
	for _, w := range goaway.DefaultProfanities {
		addGoAway(w)
	}
	for w := range abusiveWords {
		addGoAway(w)
	}
	// Add severe cross-language ASCII terms so leetspeak forms (e.g., "m13rd4", "p3nd3j0", "sch31ss3") are caught.
	for _, extra := range []string{
		"mierda", "pendejo", "cabron", "gilipollas", "hijoputa", "maricon", "chingar",
		"merde", "putain", "salope", "connard", "encule",
		"scheisse", "arschloch", "hurensohn", "fotze", "wichser",
		"stronzo", "vaffanculo", "coglione", "troia",
		"kurwa", "pierdol", "skurwysyn",
		"orospu", "siktir", "amcik",
		"kanker", "klootzak",
	} {
		addGoAway(extra)
	}

	falsePositives := make([]string, 0, len(goaway.DefaultFalsePositives)+len(multilingualFalsePositives))
	falsePositives = append(falsePositives, goaway.DefaultFalsePositives...)
	for w := range multilingualFalsePositives {
		if isPureASCIIAlpha(w) {
			falsePositives = append(falsePositives, w)
		}
	}
	for w := range diacriticSensitiveFolded {
		if isPureASCIIAlpha(w) {
			falsePositives = append(falsePositives, w)
		}
	}

	m.goAwayDetector = goaway.NewProfanityDetector().
		WithExactWord(true).
		WithSanitizeAccents(true).
		WithSanitizeLeetSpeak(true).
		WithSanitizeSpecialCharacters(true).
		WithSanitizeSpaces(false).
		WithCustomDictionary(profanities, falsePositives, goaway.DefaultFalseNegatives)

	return m
}

func containsLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

func isPureASCIIAlpha(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 'a' || s[i] > 'z' {
			return false
		}
	}
	return true
}

func containsNonSpacedScript(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Thai, r) {
			return true
		}
	}
	return false
}

func removeSpaces(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if !unicode.IsSpace(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// foldLatinExtended lowers and folds Latin diacritics and extended Latin letters
// (such as ß, ø, ł, ı, ğ, ş, č, š, ž) while preserving non-Latin scripts intact.
func foldLatinExtended(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	var prevLatin bool
	for _, r := range s {
		if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) || unicode.Is(unicode.Me, r) {
			if prevLatin {
				continue
			}
			b.WriteRune(r)
			continue
		}
		lr := unicode.ToLower(r)
		switch lr {
		case 'ß':
			b.WriteString("ss")
			prevLatin = true
		case 'æ':
			b.WriteString("ae")
			prevLatin = true
		case 'œ':
			b.WriteString("oe")
			prevLatin = true
		case 'ø':
			b.WriteByte('o')
			prevLatin = true
		case 'ł':
			b.WriteByte('l')
			prevLatin = true
		case 'đ', 'ð':
			b.WriteByte('d')
			prevLatin = true
		case 'þ':
			b.WriteString("th")
			prevLatin = true
		case 'ı':
			b.WriteByte('i')
			prevLatin = true
		case 'ğ':
			b.WriteByte('g')
			prevLatin = true
		case 'ş', 'š', 'ś':
			b.WriteByte('s')
			prevLatin = true
		case 'ç', 'č', 'ć':
			b.WriteByte('c')
			prevLatin = true
		case 'ž', 'ź', 'ż':
			b.WriteByte('z')
			prevLatin = true
		case 'ñ', 'ń':
			b.WriteByte('n')
			prevLatin = true
		case 'ř':
			b.WriteByte('r')
			prevLatin = true
		case 'ě':
			b.WriteByte('e')
			prevLatin = true
		case 'ů', 'ű':
			b.WriteByte('u')
			prevLatin = true
		case 'ő':
			b.WriteByte('o')
			prevLatin = true
		default:
			folded := foldRune(lr)
			b.WriteRune(folded)
			prevLatin = unicode.Is(unicode.Latin, lr)
		}
	}
	return b.String()
}

// tokenizeUnicodeWords splits text into tokens of Unicode letters and digits.
func tokenizeUnicodeWords(s string) []string {
	var tokens []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return tokens
}

// foldConfusablesIfMixed folds Cyrillic/Greek homoglyphs into Latin ASCII when
// a token mixes Latin with another script or uses non-Russian confusable runes.
func foldConfusablesIfMixed(tok string) (string, bool) {
	hasLatin := false
	hasNonLatin := false
	hasSpoofRune := false
	for _, r := range tok {
		if unicode.Is(unicode.Latin, r) {
			hasLatin = true
		} else if unicode.Is(unicode.Cyrillic, r) || unicode.Is(unicode.Greek, r) {
			hasNonLatin = true
			if nonRussianCyrillicConfusables[r] {
				hasSpoofRune = true
			}
		}
	}
	if !hasNonLatin || (!hasLatin && !hasSpoofRune) {
		return tok, false
	}
	var b strings.Builder
	b.Grow(len(tok))
	for _, r := range tok {
		if mapped, ok := confusableToLatin[r]; ok {
			b.WriteRune(mapped)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String(), true
}

// asciiOnlyForGoAway produces an ASCII-only string suitable for TwiN/go-away
// (which recommends filtering non-ASCII runes). Mixed-script tokens have their
// homoglyphs folded first so "fυсk" and "рutа" are normalized before detection.
func asciiOnlyForGoAway(nfkcLower string) string {
	// Fold Latin diacritics first, then replace mixed-script homoglyphs per whitespace chunk.
	folded := foldLatinExtended(nfkcLower)
	fields := strings.Fields(folded)
	var out strings.Builder
	out.Grow(len(folded))
	for i, f := range fields {
		if i > 0 {
			out.WriteByte(' ')
		}
		if deconf, changed := foldConfusablesIfMixed(f); changed {
			f = deconf
		}
		for _, r := range f {
			if r >= ' ' && r <= '~' {
				out.WriteRune(r)
			}
		}
	}
	return out.String()
}

func (m *multilingualModerator) containsAbuse(raw string) bool {
	if raw == "" {
		return false
	}
	// Step 1: Unicode NFKC normalization catches fullwidth, math bold/italic, and compatibility spoofing.
	nfkcLower := strings.ToLower(norm.NFKC.String(raw))

	// Step 2: Non-space-delimited scripts (Chinese, Japanese, Thai) substring check.
	if containsNonSpacedScript(nfkcLower) {
		compact := removeSpaces(nfkcLower)
		for _, sub := range m.substrings {
			if strings.Contains(compact, sub) {
				return true
			}
		}
	}

	// Step 3: Native Unicode tokenization (handles Latin, Cyrillic, Arabic, Persian, Hindi, Korean, etc.).
	exactTokens := tokenizeUnicodeWords(nfkcLower)
	if len(exactTokens) > 0 {
		foldedTokens := make([]string, len(exactTokens))
		for i, tok := range exactTokens {
			if deconf, changed := foldConfusablesIfMixed(tok); changed {
				tok = deconf
				exactTokens[i] = deconf
			}
			ftok := foldLatinExtended(tok)
			foldedTokens[i] = ftok

			if _, bad := m.exactWords[tok]; bad {
				return true
			}
			if _, bad := m.foldedWords[ftok]; bad {
				return true
			}
			if _, bad := abusiveWords[ftok]; bad {
				return true
			}
			if len([]rune(tok)) >= 4 {
				if _, bad := m.collapsedWords[collapseRepeats(tok)]; bad {
					return true
				}
			}
			if len([]rune(ftok)) >= 4 {
				c := collapseRepeats(ftok)
				if _, bad := m.collapsedWords[c]; bad {
					return true
				}
				if _, bad := abusiveWordsCollapsed[c]; bad {
					return true
				}
			}
		}

		// Multi-word phrase checks in both exact Unicode and folded forms.
		exactJoined := strings.Join(exactTokens, " ")
		for _, phrase := range m.exactPhrases {
			if containsPhrase(exactJoined, phrase) {
				return true
			}
		}
		foldedJoined := strings.Join(foldedTokens, " ")
		for _, phrase := range m.foldedPhrases {
			if containsPhrase(foldedJoined, phrase) {
				return true
			}
		}

		// Unicode separator-obfuscated single-rune runs (e.g., "б.л.я.т.ь", "p.u.t.a", "س ك س").
		for i := 0; i < len(exactTokens); i++ {
			if len([]rune(exactTokens[i])) != 1 {
				continue
			}
			var runExact, runFolded strings.Builder
			count := 0
			j := i
			for j < len(exactTokens) && len([]rune(exactTokens[j])) == 1 {
				runExact.WriteString(exactTokens[j])
				runFolded.WriteString(foldedTokens[j])
				count++
				j++
			}
			if count >= 3 {
				combExact := runExact.String()
				combFolded := runFolded.String()
				if _, bad := m.exactWords[combExact]; bad {
					return true
				}
				if _, bad := m.foldedWords[combFolded]; bad {
					return true
				}
				if _, bad := abusiveWords[combFolded]; bad {
					return true
				}
			}
			i = j - 1
		}
	}

	// Step 4: TwiN/go-away for leetspeak and special-character evasion (e.g., "@$$h073", "$h!t", "f_u_c_k").
	if m.goAwayDetector != nil {
		asciiText := asciiOnlyForGoAway(nfkcLower)
		if asciiText != "" {
			if m.goAwayDetector.IsProfane(asciiText) {
				return true
			}
			// Also check each whitespace-delimited token with special characters collapsed
			// (e.g., "f_u_c_k" -> "fuck", "m.i.e.r.d.a" -> "mierda", "$h!t" -> "shit").
			for _, field := range strings.Fields(asciiText) {
				stripped := stripInlinePunctuationAndMapLeet(field)
				if len(stripped) >= 4 {
					if _, bad := m.foldedWords[stripped]; bad {
						return true
					}
					if _, bad := abusiveWords[stripped]; bad {
						return true
					}
					if m.goAwayDetector.IsProfane(stripped) {
						return true
					}
				}
			}
		}
	}

	return false
}

func stripInlinePunctuationAndMapLeet(field string) string {
	var b strings.Builder
	b.Grow(len(field))
	for _, r := range field {
		mapped := mapLeet(unicode.ToLower(r))
		if mapped >= 'a' && mapped <= 'z' {
			b.WriteRune(mapped)
		}
	}
	return b.String()
}
