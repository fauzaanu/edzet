package benchmark

import (
	"cmp"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Thaana code points: consonants U+0780–U+07A5 and U+07B1 (ޱ), and the vowel
// and sukun signs (fili) U+07A6–U+07B0.
func isThaanaConsonant(r rune) bool { return (r >= 0x0780 && r <= 0x07A5) || r == 0x07B1 }
func isFili(r rune) bool            { return r >= 0x07A6 && r <= 0x07B0 }

func isForeign(r rune) bool {
	if r >= 0x0600 && r <= 0x06FF {
		// Dhivehi uses the Arabic comma, semicolon and question mark.
		return r != 0x060C && r != 0x061B && r != 0x061F
	}
	if !unicode.IsLetter(r) && !unicode.IsMark(r) {
		return false
	}
	return !unicode.In(r, unicode.Latin, unicode.Thaana, unicode.Common, unicode.Inherited)
}

var codeSpans = regexp.MustCompile("(?s)```.*?```|`[^`\n]*`")

// latinAllowance is the share of Thaana letters that already earns full marks,
// so names and technical terms in English cost nothing.
const latinAllowance = 0.85

// ScoreThaana measures the Thaana hygiene of the prose in text. Markdown code
// is ignored.
func ScoreThaana(text string) ThaanaMetrics {
	runes := []rune(codeSpans.ReplaceAllString(text, " "))
	var m ThaanaMetrics
	otherLetters, valid, broken := 0, 0, 0
	at := func(i int) rune {
		if i >= 0 && i < len(runes) {
			return runes[i]
		}
		return 0
	}
	for i, r := range runes {
		if isForeign(r) {
			m.ForeignLeakCount++
		}
		switch {
		case isThaanaConsonant(r):
			m.ThaanaLetters++
			next := at(i + 1)
			switch {
			case isFili(next):
				// A second fili is counted as broken below.
				valid++
			case (r == 'ނ' || r == 'ޱ') && isThaanaConsonant(next) && isFili(at(i+2)):
				// A bare noonu before a voweled consonant is prenasalization.
				valid++
			default:
				broken++
			}
		case isFili(r):
			m.ThaanaFili++
			// Stacked on another fili, or on no consonant at all.
			if !isThaanaConsonant(at(i - 1)) {
				broken++
			}
		case unicode.IsLetter(r):
			otherLetters++
		}
	}
	if total := m.ThaanaLetters + otherLetters; total > 0 {
		m.ThaanaRatio = float64(m.ThaanaLetters) / float64(total)
	}
	if valid+broken > 0 {
		m.ValidFiliRatio = float64(valid) / float64(valid+broken)
	}
	if m.ThaanaLetters == 0 {
		return m
	}
	leak := max(0, 1-5*float64(m.ForeignLeakCount)/float64(m.ThaanaLetters+otherLetters))
	m.HygieneScore = 100 * min(1, m.ThaanaRatio/latinAllowance) * m.ValidFiliRatio * leak
	return m
}

// minWritingLetters is the shortest writing answer that is not penalised.
const minWritingLetters = 40

func scoreWriting(m ThaanaMetrics) float64 {
	return m.HygieneScore * min(1, float64(m.ThaanaLetters)/minWritingLetters)
}

var dotted = strings.NewReplacer("ޙ", "ހ", "ޚ", "ހ", "ޢ", "އ", "ޣ", "އ", "ޞ", "ސ", "ޠ", "ތ",
	"ޡ", "ތ", "ޘ", "ތ", "ޛ", "ދ", "ޝ", "ސ", "ޥ", "ވ", "ޤ", "ގ")

// normalizeDotted folds the dotted Thaana letters used for Arabic sounds into
// their plain forms.
func normalizeDotted(text string) string { return dotted.Replace(text) }

const (
	charOrder = 6
	wordOrder = 2
	chrfBeta  = 2
)

// chrfWords splits text into words, with punctuation as words of its own.
func chrfWords(text string) []string {
	var b strings.Builder
	for _, r := range text {
		if unicode.IsPunct(r) {
			b.WriteByte(' ')
			b.WriteRune(r)
			b.WriteByte(' ')
		} else {
			b.WriteRune(r)
		}
	}
	return strings.Fields(b.String())
}

func ngrams(units []string, n int, separator string) map[string]int {
	counts := map[string]int{}
	for i := 0; i+n <= len(units); i++ {
		counts[strings.Join(units[i:i+n], separator)]++
	}
	return counts
}

func chars(text string) []string {
	var out []string
	for _, r := range text {
		if !unicode.IsSpace(r) {
			out = append(out, string(r))
		}
	}
	return out
}

// chrfPP is the chrF++ score (0..100) of hypothesis against reference:
// character n-grams 1 to 6 and word n-grams 1 to 2, with precision and recall
// averaged over the orders both texts have, and beta 2.
func chrfPP(hypothesis, reference string) float64 {
	var precision, recall float64
	orders := 0
	add := func(hyp, ref []string, upTo int, separator string) {
		for n := 1; n <= upTo; n++ {
			h, r := ngrams(hyp, n, separator), ngrams(ref, n, separator)
			if len(h) == 0 || len(r) == 0 {
				continue
			}
			match, hTotal, rTotal := 0, 0, 0
			for gram, count := range h {
				hTotal += count
				match += min(count, r[gram])
			}
			for _, count := range r {
				rTotal += count
			}
			precision += float64(match) / float64(hTotal)
			recall += float64(match) / float64(rTotal)
			orders++
		}
	}
	add(chars(hypothesis), chars(reference), charOrder, "")
	add(chrfWords(hypothesis), chrfWords(reference), wordOrder, " ")
	if orders == 0 {
		return 0
	}
	precision /= float64(orders)
	recall /= float64(orders)
	if precision+recall == 0 {
		return 0
	}
	const b2 = chrfBeta * chrfBeta
	return 100 * (1 + b2) * precision * recall / (b2*precision + recall)
}

func trimPunct(text string) string {
	return strings.TrimFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r)
	})
}

// extractLabel reads a class label from a reply. A reply naming exactly one
// valid label yields it; anything else is returned as it is and scores zero.
func extractLabel(reply string) string {
	text := trimPunct(strings.ToLower(reply))
	if slices.Contains(classLabels, text) {
		return text
	}
	found := ""
	for _, word := range strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) }) {
		if !slices.Contains(classLabels, word) {
			continue
		}
		if found != "" && found != word {
			return text
		}
		found = word
	}
	if found != "" {
		return found
	}
	return text
}

// weightedF1 is the support-weighted F1 (0..100) over the gold classes.
func weightedF1(gold, predicted []string) float64 {
	if len(gold) == 0 || len(gold) != len(predicted) {
		return 0
	}
	support, guessed, correct := map[string]int{}, map[string]int{}, map[string]int{}
	for i := range gold {
		support[gold[i]]++
		guessed[predicted[i]]++
		if gold[i] == predicted[i] {
			correct[gold[i]]++
		}
	}
	// Sorted so the floating point sum is the same every time.
	classes := make([]string, 0, len(support))
	for class := range support {
		classes = append(classes, class)
	}
	slices.Sort(classes)
	total := 0.0
	for _, class := range classes {
		if c := correct[class]; c > 0 {
			total += float64(support[class]) * 2 * float64(c) / float64(support[class]+guessed[class])
		}
	}
	return 100 * total / float64(len(gold))
}

// entityF1 is the micro F1 (0..100) over token positions tagged as entities:
// "O" never counts as a hit. The bool is false when neither side has one.
func entityF1(gold, predicted []string) (float64, bool) {
	hits, goldEntities, predictedEntities := 0, 0, 0
	for i := range gold {
		if gold[i] != "O" {
			goldEntities++
		}
		if i < len(predicted) && predicted[i] != "O" {
			predictedEntities++
			if predicted[i] == gold[i] {
				hits++
			}
		}
	}
	if goldEntities+predictedEntities == 0 {
		return 0, false
	}
	return 100 * 2 * float64(hits) / float64(goldEntities+predictedEntities), true
}

var fence = regexp.MustCompile("(?s)^```[A-Za-z]*\\s*(.*?)\\s*```$")

// redactedValue matches a value that secret redaction left unquoted, as in
// "token":[redacted].
var redactedValue = regexp.MustCompile(`("\s*:\s*)\[redacted\]`)

// parseNER reads the JSON array of a reply, with or without a code fence. Each
// item names its text "word" or "token".
func parseNER(reply string) ([]NERToken, bool) {
	text := strings.TrimSpace(reply)
	if m := fence.FindStringSubmatch(text); m != nil {
		text = m[1]
	}
	text = redactedValue.ReplaceAllString(text, `${1}"[redacted]"`)
	var items []struct {
		Word  string `json:"word"`
		Token string `json:"token"`
		Label string `json:"label"`
	}
	if !strings.HasPrefix(text, "[") || json.Unmarshal([]byte(text), &items) != nil {
		return nil, false
	}
	tokens := make([]NERToken, len(items))
	for i, item := range items {
		tokens[i] = NERToken{Token: cmp.Or(item.Word, item.Token), Label: item.Label}
	}
	return tokens, true
}

func normalizeTag(tag string) string {
	tag = strings.ToUpper(strings.TrimSpace(tag))
	if tag == "" {
		return "O"
	}
	return tag
}

// alignTags matches predicted tags to gold by position, as FENVARU does,
// padding with "O" or truncating.
func alignTags(gold, predicted []NERToken) ([]string, []string) {
	g, p := make([]string, len(gold)), make([]string, len(gold))
	for i := range gold {
		g[i], p[i] = normalizeTag(gold[i].Label), "O"
		if i < len(predicted) {
			p[i] = normalizeTag(predicted[i].Label)
		}
	}
	return g, p
}

func answerTokens(text string) []string {
	var out []string
	for _, word := range strings.Fields(normalizeDotted(text)) {
		if word = trimPunct(word); word != "" {
			out = append(out, word)
		}
	}
	return out
}

// scoreQA returns exact match and bag-of-words token F1, both 0..100.
func scoreQA(answer, reference string) (exact, f1 float64) {
	a, r := answerTokens(answer), answerTokens(reference)
	if len(a) == 0 || len(r) == 0 {
		return 0, 0
	}
	if slices.Equal(a, r) {
		exact = 100
	}
	left := map[string]int{}
	for _, word := range r {
		left[word]++
	}
	common := 0
	for _, word := range a {
		if left[word] > 0 {
			left[word]--
			common++
		}
	}
	return exact, 100 * 2 * float64(common) / float64(len(a)+len(r))
}

// ocrFence matches a reply wrapped whole in a code fence.
var ocrFence = regexp.MustCompile("(?s)^```[^\n`]*\n(.*?)\n?```$")

// ocrText prepares a transcription for comparison: no code fence, no invisible
// direction marks, and every run of whitespace (line breaks included, since
// models differ on where an image's lines wrap) as one space.
func ocrText(text string) string {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if m := ocrFence.FindStringSubmatch(text); m != nil {
		text = m[1]
	}
	text = strings.Map(func(r rune) rune {
		if r == 0xFEFF || r == 0x200E || r == 0x200F || (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) {
			return -1
		}
		return r
	}, text)
	return strings.Join(strings.Fields(text), " ")
}

var plainPunctuation = strings.NewReplacer("“", `"`, "”", `"`, "„", `"`, "«", `"`, "»", `"`,
	"‘", "'", "’", "'", "‚", "'", "،", ",", "؛", ";", "؟", "?")

func ocrNormalize(text string) string {
	return strings.Join(strings.Fields(plainPunctuation.Replace(normalizeDotted(text))), " ")
}

// levenshtein is the number of insertions, deletions and substitutions that
// turn a into b.
func levenshtein[T comparable](a, b []T) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range a {
		diagonal := row[0]
		row[0] = i + 1
		for j := range b {
			cost := diagonal
			if a[i] != b[j] {
				cost++
			}
			diagonal = row[j+1]
			row[j+1] = min(cost, row[j]+1, row[j+1]+1)
		}
	}
	return row[len(b)]
}

// editAccuracy is 100 minus the error rate against reference, within 0..100.
func editAccuracy[T comparable](predicted, reference []T) float64 {
	// A reply over twice as long cannot score, so the table is not built.
	if len(reference) == 0 || len(predicted) >= 2*len(reference) {
		return 0
	}
	return max(0, 100*(1-float64(levenshtein(predicted, reference))/float64(len(reference))))
}

// scoreOCR returns character accuracy (100 - CER), the same after
// normalization, and word accuracy (100 - WER).
func scoreOCR(output, reference string) (char, normalized, word float64) {
	p, r := ocrText(output), ocrText(reference)
	return editAccuracy([]rune(p), []rune(r)),
		editAccuracy([]rune(ocrNormalize(p)), []rune(ocrNormalize(r))),
		editAccuracy(strings.Fields(p), strings.Fields(r))
}

// scoreItem fills the task's scores into result from result.Output.
func scoreItem(item Item, result *ItemResult) {
	output := strings.TrimSpace(result.Output)
	switch item.Task {
	case TaskMT:
		result.ChrfPP = chrfPP(output, item.Reference)
		result.NormalizedChrfPP = chrfPP(normalizeDotted(output), normalizeDotted(item.Reference))
		result.Score = result.ChrfPP
	case TaskClassification:
		result.GoldLabel, result.PredictedLabel = item.Label, extractLabel(output)
		if result.PredictedLabel == result.GoldLabel {
			result.Score = 100
		}
	case TaskNER:
		predicted, ok := parseNER(output)
		result.JSONValid = ok
		result.GoldTags, result.PredictedTags = alignTags(item.Tokens, predicted)
		result.WeightedF1 = weightedF1(result.GoldTags, result.PredictedTags)
		var hasEntities bool
		result.EntityF1, hasEntities = entityF1(result.GoldTags, result.PredictedTags)
		// An unreadable reply scores nothing, even where every gold tag is O.
		if !ok {
			result.WeightedF1, result.EntityF1 = 0, 0
		}
		result.Score = result.EntityF1
		if !hasEntities {
			result.Score = result.WeightedF1
		}
	case TaskQA:
		result.ExactMatch, result.TokenF1 = scoreQA(output, item.Reference)
		result.Score = result.TokenF1
	case TaskOCR:
		result.Score, result.OCRNormScore, result.OCRWordScore = scoreOCR(output, item.Reference)
	}
	if item.Task == TaskMT || item.Task == TaskQA || item.Task == TaskOCR || item.Task == TaskWriting {
		metrics := ScoreThaana(output)
		result.Thaana = &metrics
		if item.Task == TaskWriting {
			result.Score = scoreWriting(metrics)
		}
	}
}

type mean struct {
	sum float64
	n   int
}

func (m *mean) add(v float64) { m.sum += v; m.n++ }

func (m mean) value() *float64 {
	if m.n == 0 {
		return nil
	}
	v := m.sum / float64(m.n)
	return &v
}

// scorecards aggregates a run, one card per target in the order configured.
func scorecards(run *storedRun) []ModelScorecard {
	enabled := map[string]bool{}
	for _, item := range run.Items {
		enabled[item.ID] = true
	}
	arena := arenaStats(run)
	cards := make([]ModelScorecard, 0, len(run.Config.Targets))
	for _, target := range run.Config.Targets {
		key := target.Key()
		card := ModelScorecard{TargetKey: key, Target: target, TotalItems: len(run.Items), ArenaElo: baseElo}
		var mt, qa, exact, hygiene, writing, latency mean
		var ocr, ocrNorm, ocrWord mean
		var goldLabels, labels, goldTags, tags []string
		var chars, millis float64
		for _, result := range run.Results {
			if result.TargetKey != key || !enabled[result.ItemID] {
				continue
			}
			if result.Error != "" {
				card.FailedItems++
				continue
			}
			card.CompletedItems++
			latency.add(float64(result.LatencyMs))
			chars += float64(result.Chars)
			millis += float64(result.LatencyMs)
			if result.Thaana != nil {
				hygiene.add(result.Thaana.HygieneScore)
			}
			switch result.Task {
			case TaskMT:
				mt.add(result.ChrfPP)
			case TaskClassification:
				goldLabels, labels = append(goldLabels, result.GoldLabel), append(labels, result.PredictedLabel)
			case TaskNER:
				goldTags, tags = append(goldTags, result.GoldTags...), append(tags, result.PredictedTags...)
			case TaskQA:
				qa.add(result.TokenF1)
				exact.add(result.ExactMatch)
			case TaskOCR:
				ocr.add(result.Score)
				ocrNorm.add(result.OCRNormScore)
				ocrWord.add(result.OCRWordScore)
			case TaskWriting:
				writing.add(result.Score)
			}
		}
		card.MTScore, card.QAScore, card.QAExactMatch = mt.value(), qa.value(), exact.value()
		card.ThaanaHygiene, card.WritingHygiene = hygiene.value(), writing.value()
		card.OCRScore, card.OCRNormScore, card.OCRWordScore = ocr.value(), ocrNorm.value(), ocrWord.value()
		if n := len(goldLabels); n > 0 {
			f1 := weightedF1(goldLabels, labels)
			hits := 0
			for i := range goldLabels {
				if goldLabels[i] == labels[i] {
					hits++
				}
			}
			accuracy := 100 * float64(hits) / float64(n)
			card.ClassificationScore, card.ClassificationAccuracy = &f1, &accuracy
		}
		if len(goldTags) > 0 {
			weighted := weightedF1(goldTags, tags)
			entity, ok := entityF1(goldTags, tags)
			if !ok {
				entity = weighted
			}
			card.NERScore, card.NERWeightedF1 = &entity, &weighted
		}
		var overall mean
		for _, score := range []*float64{card.MTScore, card.ClassificationScore, card.NERScore, card.QAScore, card.OCRScore} {
			if score != nil {
				overall.add(*score)
			}
		}
		card.OverallScore = overall.value()
		if !slices.ContainsFunc(run.Config.Tasks, func(t TaskKind) bool { return t != TaskWriting }) {
			card.OverallScore = card.WritingHygiene
		}
		if v := latency.value(); v != nil {
			card.AvgLatencyMs = *v
		}
		if millis > 0 {
			card.AvgCharsPerSec = chars / (millis / 1000)
		}
		if stats := arena[key]; stats != nil {
			card.ArenaElo, card.ArenaWins, card.ArenaLosses, card.ArenaTies, card.ArenaVotes =
				stats.elo, stats.wins, stats.losses, stats.ties, stats.votes
		}
		cards = append(cards, card)
	}
	return cards
}
