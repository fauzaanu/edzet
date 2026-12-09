package benchmark

// writingItems is Edzet's own open writing pack (AGPL-3.0, like the rest of
// Edzet). Quality is judged by the writer in the blind arena.
func writingItems() []Item {
	item := func(id, title, register, input string) Item {
		return Item{ID: id, Task: TaskWriting, Source: "edzet", Title: title, Register: register, Input: input}
	}
	return []Item{
		item("writing-formal-letter", "Council request letter", "މާތް",
			"Write a short official request letter in Dhivehi, in the formal (މާތް) register, to a local island council requesting permission to hold a weekend community reading workshop at the community hall."),
		item("writing-highest-greeting", "Exhibition welcome address", "އެންމެ މާތް",
			"Write a brief formal welcome address of 3 to 4 sentences in the highest register (އެންމެ މާތް) of Dhivehi for the opening of a national cultural exhibition attended by senior dignitaries."),
		item("writing-ordinary-explain", "Why backups matter", "އާދައިގެ",
			"Explain in simple, natural everyday Dhivehi (އާދައިގެ) why backing up important documents to two places matters. Your reader is a family member who is not technical. Write one short paragraph."),
		item("writing-literary-harbour", "Dusk over the harbour", "އަދަބީ",
			"Write a vivid literary (އަދަބީ) Dhivehi passage of 4 to 5 sentences describing dusk settling over a Maldivian island harbour (ފަޅުތެރެ)."),
		item("writing-summary", "Summarize solar energy", "އާދައިގެ",
			"Summarize the following paragraph in 2 crisp Dhivehi sentences.\n\n"+
				"ރާއްޖޭގެ ގިނަ ރަށްތަކުގައި މިހާރު އިރުގެ އަލިން ކަރަންޓު އުފެއްދުމަށް ސޯލާ ޕެނަލް ބަހައްޓަމުން ގެންދެއެވެ. "+
				"މީގެ ސަބަބުން ޑީޒަލަށް ކުރާ ޚަރަދު ކުޑަވެ، ތިމާވެއްޓަށް ވާ ގެއްލުން މަދުވެއެވެ. "+
				"ނަމަވެސް ޕެނަލް ބަހައްޓާނެ ޖާގައިގެ ދަތިކަމާއި ބެޓަރީގެ އަގު ބޮޑުކަމަކީ އަދިވެސް ކުރިމަތިވާ ގޮންޖެހުންތަކެކެވެ. "+
				"އެހެންކަމުން މި މަސައްކަތަށް އާންމުންގެ ބައިވެރިވުމާއި ސަރުކާރުގެ އެހީ ވަރަށް މުހިންމެވެ."),
		item("writing-mixed-tech", "Markdown and offline files", "އާދައިގެ",
			"Write a short helpful note in natural Dhivehi explaining what Markdown files are and why storing documents offline is useful. Keep technical terms such as Markdown and PDF in English inside the Dhivehi prose."),
	}
}
