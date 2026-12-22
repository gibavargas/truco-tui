package chatguard

import (
	"errors"
	"testing"
)

func TestMultilingualCoverageLoaded(t *testing.T) {
	langs, terms := MultilingualCoverage()
	if langs < 25 {
		t.Fatalf("expected >= 25 languages from LDNOOBW corpus, got %d", langs)
	}
	if terms < 1500 {
		t.Fatalf("expected >= 1500 normalized multilingual terms, got %d", terms)
	}
}

func TestValidateTextBlocksAbuseAcrossManyLanguages(t *testing.T) {
	cases := []struct {
		lang string
		msg  string
	}{
		// Portuguese (BR/PT)
		{"pt", "seu arrombado"},
		{"pt", "c4r4lh0 mano"},
		{"pt", "vai tomar no cu"},
		// English + TwiN/go-away leetspeak & special-char evasion
		{"en", "what an @$$h073"},
		{"en", "f_u_c_k you"},
		{"en", "$h!t play"},
		{"en", "b1tch please"},
		{"en", "m0th3rfuck3r"},
		// Spanish
		{"es", "eres un gilipollas"},
		{"es", "hijo de puta"},
		{"es", "vete a la mierda"},
		{"es", "p3nd3j0"},
		// French
		{"fr", "espèce de connard"},
		{"fr", "sale putain"},
		{"fr", "pédé"},
		// German
		{"de", "du arschloch"},
		{"de", "scheiße"},
		{"de", "hurensohn"},
		// Italian
		{"it", "vaffanculo"},
		{"it", "sei uno stronzo"},
		// Dutch
		{"nl", "klootzak"},
		// Polish
		{"pl", "kurwa mać"},
		// Czech (diacritic preserved)
		{"cs", "ty piča"},
		// Turkish (diacritic preserved)
		{"tr", "siktir git"},
		{"tr", "göt"},
		// Russian (Cyrillic)
		{"ru", "иди на хуй"},
		{"ru", "ты блять"},
		{"ru", "сука"},
		{"ru-obf", "б.л.я.т.ь"},
		// Arabic
		{"ar", "شرموطة"},
		// Persian
		{"fa", "جنده"},
		// Hindi (Devanagari)
		{"hi", "बहनचोद"},
		// Chinese (non-spaced CJK substring)
		{"zh", "你这个傻逼快出牌"},
		{"zh", "操你妈"},
		// Japanese (non-spaced CJK/kana substring)
		{"ja", "ちんこ出すな"},
		// Korean (Hangul)
		{"ko", "씨발 뭐해"},
		// Thai (non-spaced substring)
		{"th", "เล่นอะไรวะควย"},
		// Unicode NFKC fullwidth & mathematical styled evasion
		{"nfkc-fullwidth", "ｆｕｃｋ you"},
		{"nfkc-math", "𝐟𝐮𝐜𝐤"},
		// Cross-script Cyrillic/Greek homoglyph spoofing
		{"homoglyph-cyr", "рutа"},
		{"homoglyph-grk", "fυсk"},
	}

	for _, tc := range cases {
		_, err := ValidateText(tc.msg)
		var ge *GuardError
		if !errors.As(err, &ge) || ge.Code != CodeAbusiveContent {
			t.Errorf("[%s] ValidateText(%q) = %v, want GuardError(%s)", tc.lang, tc.msg, err, CodeAbusiveContent)
		}
	}
}

func TestValidateTextMultilingualNoFalsePositives(t *testing.T) {
	benign := []string{
		// Truco & PT-BR everyday conversation
		"Pede truco agora!",
		"Fica tranquilo, tenho zap!",
		"Topa jogar uma de 4?",
		"O 7 de ouros é pica-fumo no Mineiro",
		"4 de paus na mesa",
		"Tenho copas e espadas",
		"Bora tomar uma cerveja depois do jogo",
		"Meu computador travou",
		"Que disputa boa nessa mão!",
		"Gol! Boa jogada, parceiro!",
		"Pelé do truco",
		"Oi Anita, tudo bem?",
		"Vamos comer depois",
		// English
		"I am ready, I got this hand!",
		"Raise the stake to 6",
		"That was a hard round, big fan of this game",
		"class pass assassin cocktail canal",
		"Peter is my partner",
		// Spanish
		"Juego con mi amigo del barrio",
		"Trio de cartas buenas",
		"Buen juego, gracias!",
		// French
		"Salut mon ami, bon jeu!",
		"Merci beaucoup",
		// German
		"Bitte spiel deine Karte, nicht so schnell!",
		"Gutes Spiel, danke!",
		// Italian
		"Ciao, buon gioco!",
		// Russian (authentic benign Russian should NOT trigger homoglyph false positives)
		"Привет, хорошая игра!",
		"Давай сыграем еще раз",
		"Это был отличный ход",
		// Japanese / Chinese / Korean / Arabic / Hindi benign greetings
		"こんにちは、いい勝負ですね",
		"你好，我们来玩牌吧",
		"안녕하세요, 좋은 게임이에요",
		"مرحبا، لعبة جميلة",
		"नमस्ते, अच्छा खेल है",
	}

	for _, msg := range benign {
		if got, err := ValidateText(msg); err != nil || got == "" {
			t.Errorf("ValidateText(%q) false-positive block: got=%q err=%v", msg, got, err)
		}
	}
}
