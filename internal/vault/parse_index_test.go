package vault

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestParseIndexLinksTagsTasksHeadings(t *testing.T) {
	t.Parallel()
	body := strings.Join([]string{
		"# Project Plan #", // 1
		"",                 // 2
		"See [[Budget]] and [[Notes#Open items|the notes]] #work #Work", // 3
		"- [ ] Call the bank #todo",                                     // 4
		"  * [x] Sent the letter",                                       // 5
		"1. [X] Numbered done",                                          // 6
		"- [] not a task",                                               // 7
		"-[ ] not a task either",                                        // 8
		"## Second heading",                                             // 9
		"![[chart.png]] and [[#Second heading]]",                        // 10
		"> - [ ] quoted task",                                           // 11
		"#notheading and (#paren) but not a#b or #123 or http://x.io/#frag", // 12
	}, "\n")
	got := ParseIndex(body)

	type link struct {
		target, heading, alias string
		embed                  bool
		line                   int
	}
	var links []link
	for _, l := range got.Links {
		links = append(links, link{l.Target, l.Heading, l.Alias, l.Embed, l.Line})
	}
	wantLinks := []link{
		{"Budget", "", "", false, 3},
		{"Notes", "Open items", "the notes", false, 3},
		{"chart.png", "", "", true, 10},
		{"", "Second heading", "", false, 10},
	}
	if !reflect.DeepEqual(links, wantLinks) {
		t.Fatalf("links = %+v\nwant %+v", links, wantLinks)
	}
	if want := []string{"work", "todo", "notheading", "paren"}; !reflect.DeepEqual(got.Tags, want) {
		t.Fatalf("tags = %q, want %q", got.Tags, want)
	}
	type task struct {
		line    int
		checked bool
		text    string
	}
	var tasks []task
	for _, item := range got.Tasks {
		tasks = append(tasks, task{item.Line, item.Checked, item.Text})
	}
	wantTasks := []task{{4, false, "Call the bank #todo"}, {5, true, "Sent the letter"}, {6, true, "Numbered done"}, {11, false, "quoted task"}}
	if !reflect.DeepEqual(tasks, wantTasks) {
		t.Fatalf("tasks = %+v\nwant %+v", tasks, wantTasks)
	}
	if len(got.Headings) != 2 || got.Headings[0].Level != 1 || got.Headings[0].Text != "Project Plan" ||
		got.Headings[0].Slug != "project-plan" || got.Headings[1].Level != 2 || got.Headings[1].Line != 9 ||
		got.Headings[1].Slug != "second-heading" {
		t.Fatalf("headings = %+v", got.Headings)
	}
}

func TestParseIndexIgnoresCode(t *testing.T) {
	t.Parallel()
	body := strings.Join([]string{
		"Real [[Alpha]] #real",
		"```md",
		"[[Fenced]] #fenced",
		"- [ ] fenced task",
		"# Fenced heading",
		"```",
		"Inline `[[Code]] #code` and ``[[Two `tick` ]] #two`` then [[Beta]] #after",
		"~~~",
		"```",
		"[[Tilde]] #tilde",
		"~~~",
		"    ```",
		"[[Indented fence is text]]",
		"````",
		"```",
		"[[Still fenced]]",
		"````",
		"An unmatched ` backtick keeps [[Gamma]] #open",
	}, "\n")
	got := ParseIndex(body)
	var targets []string
	for _, l := range got.Links {
		targets = append(targets, l.Target)
	}
	if want := []string{"Alpha", "Beta", "Indented fence is text", "Gamma"}; !reflect.DeepEqual(targets, want) {
		t.Fatalf("links = %q, want %q", targets, want)
	}
	if want := []string{"real", "after", "open"}; !reflect.DeepEqual(got.Tags, want) {
		t.Fatalf("tags = %q, want %q", got.Tags, want)
	}
	if len(got.Tasks) != 0 || len(got.Headings) != 0 {
		t.Fatalf("code leaked tasks %+v or headings %+v", got.Tasks, got.Headings)
	}
}

func TestParseIndexDhivehiAndUnicode(t *testing.T) {
	t.Parallel()
	body := strings.Join([]string{
		"# ދިވެހި ސުރުޚީ",
		"މިއީ [[ބަޖެޓް ރިޕޯޓް|ބަޖެޓް]] އަދި [[ނޯޓް#ފުރަތަމަ ބައި]] #ދިވެހި #މަސައްކަތް/ކުރިއަށް",
		"- [ ] ބޭންކަށް ގުޅުން #ކުރަންވީ",
		"- [x] ސިޓީ ފޮނުވުން 😀 [[Émile Zola]] #café #日本語",
	}, "\r\n")
	got := ParseIndex(body)
	if len(got.Links) != 3 || got.Links[0].Target != "ބަޖެޓް ރިޕޯޓް" || got.Links[0].Alias != "ބަޖެޓް" ||
		got.Links[1].Target != "ނޯޓް" || got.Links[1].Heading != "ފުރަތަމަ ބައި" || got.Links[2].Target != "Émile Zola" {
		t.Fatalf("links = %+v", got.Links)
	}
	if want := []string{"ދިވެހި", "މަސައްކަތް/ކުރިއަށް", "ކުރަންވީ", "café", "日本語"}; !reflect.DeepEqual(got.Tags, want) {
		t.Fatalf("tags = %q, want %q", got.Tags, want)
	}
	if len(got.Tasks) != 2 || got.Tasks[0].Checked || !got.Tasks[1].Checked || got.Tasks[0].Text != "ބޭންކަށް ގުޅުން #ކުރަންވީ" {
		t.Fatalf("tasks = %+v", got.Tasks)
	}
	if len(got.Headings) != 1 || got.Headings[0].Text != "ދިވެހި ސުރުޚީ" || got.Headings[0].Slug != "ދިވެހި-ސުރުޚީ" {
		t.Fatalf("headings = %+v", got.Headings)
	}
	// Offsets index the body as JavaScript does, past CRLF, Thaana and an emoji.
	units := utf16.Encode([]rune(body))
	at := func(offset int, want string) {
		t.Helper()
		w := utf16.Encode([]rune(want))
		if offset+len(w) > len(units) || !reflect.DeepEqual(units[offset:offset+len(w)], w) {
			t.Fatalf("offset %d does not point at %q", offset, want)
		}
	}
	for _, l := range got.Links {
		at(l.Offset, "[[")
	}
	for _, item := range got.Tasks {
		at(item.Offset, "[")
	}
	at(got.Headings[0].Offset, "# ")
}

func TestParseIndexEdges(t *testing.T) {
	t.Parallel()
	if got := ParseIndex(""); len(got.Links)+len(got.Tags)+len(got.Tasks)+len(got.Headings) != 0 {
		t.Fatalf("empty body = %+v", got)
	}
	got := ParseIndex("[[ ]] [[a]b]] [[x [[Inner]] | [[Cell\\|Alias]] |\n####### seven\n#\n```\n[[unclosed fence]]")
	var targets []string
	for _, l := range got.Links {
		targets = append(targets, l.Target+"|"+l.Alias)
	}
	if want := []string{"Inner|", "Cell|Alias"}; !reflect.DeepEqual(targets, want) {
		t.Fatalf("links = %q, want %q", targets, want)
	}
	if len(got.Headings) != 1 || got.Headings[0].Level != 1 || got.Headings[0].Text != "" {
		t.Fatalf("headings = %+v", got.Headings)
	}
}
