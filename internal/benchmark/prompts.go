package benchmark

import "strings"

// classLabels is FENVARU's label set.
var classLabels = []string{"politics", "sports", "religion", "education", "health", "entertainment",
	"business", "fashion", "food", "history", "technology", "travel", "law"}

const noTools = " Answer from your own knowledge. Do not use any tools, read files or search."

// buildPrompt returns the system instructions and the user turn for an item.
func buildPrompt(item Item) (system, user string) {
	switch item.Task {
	case TaskOCR:
		// No noTools here: some CLIs have to use a tool to open the image.
		return "You are a Dhivehi OCR transcription engine. Transcribe all text shown in the attached image accurately in Dhivehi (Thaana) exactly as written, preserving numbers, punctuation, and paragraph breaks. Return only the transcribed text with no commentary or markdown fences.",
			"Transcribe the text in the attached image."
	case TaskMT:
		system = "You are a professional machine translator. Translate the English text into natural Dhivehi written in Thaana script. Return ONLY the Dhivehi translation, with no explanation."
		user = item.Input
	case TaskClassification:
		system = "You are a Dhivehi text classifier. Read the text and return only one label from these categories: " +
			strings.Join(classLabels, ", ") + ". Do not explain."
		user = item.Input
	case TaskNER:
		system = `You are a Dhivehi named entity recognizer. Label every token of the sentence using BIOES tagging (entity types PER, ORG, LOC, TITLE, EVENT, MISC; O for other tokens), in sentence order, splitting tokens on spaces. Format: [{"word": "...", "label": "..."}, ...]. Return only valid JSON.`
		user = item.Input
	case TaskQA:
		system = "You are a Dhivehi question answering system. Given a context and a question, extract the answer text from the context as precisely as possible. Return only the answer text, with no explanation."
		user = "Context: " + item.Context + "\nQuestion: " + item.Question
	default:
		system = "You are a skilled Dhivehi writer. Write in Thaana script. Return only the requested text, with no preamble or explanation."
		user = item.Input
	}
	return system + noTools, user
}
