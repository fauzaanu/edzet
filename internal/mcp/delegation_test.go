package mcp

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/chat"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// echoDriver is an AI harness that stays inside the test process and answers
// at once.
type echoDriver struct{}

func (echoDriver) ID() string                                     { return "fake" }
func (echoDriver) Label() string                                  { return "Fake" }
func (echoDriver) Available(context.Context) bool                 { return true }
func (echoDriver) ListModels(context.Context) ([]ai.Model, error) { return nil, nil }
func (echoDriver) Run(_ context.Context, _ ai.Request, emit func(ai.Event)) error {
	emit(ai.Event{Kind: "response", Text: "child result"})
	return nil
}

// listedRunner is the real runner with a harness list that starts no CLI.
type listedRunner struct{ *ai.Runner }

func (listedRunner) ListHarnesses() []ai.Harness {
	return []ai.Harness{{ID: "fake", Label: "Fake", Available: true, Source: "builtin"}, {ID: "offline", Label: "Offline"}}
}

func (listedRunner) ListModels(context.Context, string) []ai.Model {
	models := make([]ai.Model, 400)
	for i := range models {
		models[i] = ai.Model{ID: "vendor/a-model-with-a-long-identifier-" + jsonInt(i), Label: "A Model With A Long Name " + jsonInt(i), Efforts: []string{"low", "high"}}
	}
	models[399] = ai.Model{ID: "gpt-5.6-luna", Label: "GPT-5.6-Luna"}
	return models
}

type delegationFixture struct {
	loop  *Loopback
	w     *app.Workspace
	chats *app.Chats
	subs  *app.Subagents
}

func delegationLoopback(t *testing.T) delegationFixture {
	t.Helper()
	loop, w, _, _, dir := hybridLoopback(t)
	runner := ai.NewRunner(dir, loop.Grant, nil, nil)
	t.Cleanup(runner.Close)
	runner.RegisterHarness(echoDriver{})
	chats := app.NewChats(w, nil)
	subs := app.NewSubagents(chats, listedRunner{runner}, nil)
	app.NewAI(w, runner).SetChats(chats, subs)
	loop.SetSubagents(subs)
	return delegationFixture{loop: loop, w: w, chats: chats, subs: subs}
}

func (f delegationFixture) thread(t *testing.T) chat.Thread {
	t.Helper()
	open, err := f.w.GetOpenFolder(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	thread, err := f.chats.CreateThread(t.Context(), chat.CreateThreadRequest{ProjectID: open.Workspace.ID, Harness: "fake", Title: "Parent"})
	if err != nil {
		t.Fatal(err)
	}
	return thread
}

// granted opens a session for a run with the given grant options.
func (f delegationFixture) granted(t *testing.T, options ai.GrantOptions, readOnly bool, emit func(ai.Event)) (*sdk.ClientSession, ai.Access) {
	t.Helper()
	access, revoke := f.loop.Grant(ai.WithGrantOptions(t.Context(), options), readOnly, nil, emit)
	t.Cleanup(revoke)
	return overHTTP(t, access.URL, access.Token), access
}

type refusal struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Reason  string `json:"reason"`
}

func refused(t *testing.T, result *sdk.CallToolResult) refusal {
	t.Helper()
	var out refusal
	if err := json.Unmarshal([]byte(errorText(t, result)), &out); err != nil {
		t.Fatalf("error is not the common shape: %s", errorText(t, result))
	}
	return out
}

func viaCallTool(name, args string) string {
	return `{"name":"` + name + `","arguments":` + args + `}`
}

var threadTools = []string{"edzet_list_chat_threads", "edzet_read_chat_thread"}

func TestDelegationToolsFollowTheRunGrant(t *testing.T) {
	t.Parallel()
	f := delegationLoopback(t)
	thread := f.thread(t)
	contains := func(list []string, name string) bool {
		return strings.Contains(" "+strings.Join(list, " ")+" ", " "+name+" ")
	}

	// The owner token and runs without the grant never see the tools.
	root := overHTTP(t, f.loop.URL, f.loop.Token)
	plain, _ := f.granted(t, ai.GrantOptions{ThreadID: thread.ID}, false, nil)
	for name, session := range map[string]*sdk.ClientSession{"owner": root, "chat without sub-agents": plain} {
		wantTools(t, catalog(t, session), hybridWrite...)
		listed := found(t, session, `{"category":"delegation"}`)
		if len(listed) != 2 || !contains(listed, threadTools[0]) || !contains(listed, threadTools[1]) {
			t.Fatalf("%s: delegation category = %v", name, listed)
		}
		for _, tool := range delegationTools {
			if got := refused(t, call(t, session, "call_tool", viaCallTool(tool, `{"task":"x","taskId":"x"}`))); got.Reason != chat.ReasonNotEnabled || got.Code != "validation" {
				t.Fatalf("%s: %s through call_tool = %+v", name, tool, got)
			}
		}
	}
	if got := refused(t, call(t, plain, "delegate_task", `{"task":"x"}`)); got.Reason != chat.ReasonNotEnabled {
		t.Fatalf("direct call without the grant = %+v", got)
	}
	fullRoot := catalog(t, overHTTP(t, f.loop.URL+"?mode=full", f.loop.Token))
	for _, tool := range delegationTools {
		if fullRoot[tool] != "" {
			t.Fatalf("the owner's full catalog lists %s", tool)
		}
	}
	for _, tool := range threadTools {
		if fullRoot[tool] == "" {
			t.Fatalf("the full catalog lacks %s", tool)
		}
	}

	// A chat run with sub-agents on lists three tools directly and finds the rest.
	events := make(chan ai.Event, 64)
	session, access := f.granted(t, ai.GrantOptions{SkillMode: ai.SkillModeAuto, Delegation: true, ThreadID: thread.ID, RunID: "parent-run"}, false,
		func(event ai.Event) { events <- event })
	wantTools(t, catalog(t, session), append([]string{capabilitiesToolName, delegateToolName, taskStatusToolName}, hybridWrite...)...)
	listed := found(t, session, `{"category":"delegation"}`)
	if len(listed) != 6 || !contains(listed, taskCancelToolName) {
		t.Fatalf("delegation category of a delegating chat = %v", listed)
	}
	full := catalog(t, overHTTP(t, access.URL+"?mode=full", access.Token))
	for _, tool := range append(append([]string{}, delegationTools...), threadTools...) {
		if full[tool] == "" {
			t.Fatalf("full mode of a delegating chat lacks %s", tool)
		}
	}
	if !strings.Contains(full[delegateToolName], `"readOnlyHint":false`) && strings.Contains(full[delegateToolName], `"readOnlyHint":true`) {
		t.Fatal("delegate_task is marked read-only")
	}

	var capabilities app.Capabilities
	raw := successful(t, session, "orchestrator_capabilities", `{}`)
	if err := json.Unmarshal(raw, &capabilities); err != nil || len(raw) > 10<<10 || capabilities.Omitted == 0 ||
		capabilities.Limits.MaxDepth != 1 || capabilities.Limits.MaxWaitMs != 45000 || len(capabilities.Harnesses) != 2 {
		t.Fatalf("capabilities are %d bytes: %+v, %v", len(raw), capabilities.Limits, err)
	}

	for _, args := range []string{`{"query":"5.6 Luna"}`, `{"search":"GPT 5.6 LUNA"}`} {
		var filtered app.Capabilities
		if err := json.Unmarshal(successful(t, session, "orchestrator_capabilities", args), &filtered); err != nil ||
			len(filtered.Harnesses) != 1 || filtered.Harnesses[0].ID != "fake" ||
			len(filtered.Harnesses[0].Models) != 1 || filtered.Harnesses[0].Models[0].ID != "gpt-5.6-luna" {
			t.Fatalf("lookup %s: %+v, %v", args, filtered, err)
		}
	}
	for len(events) > 0 {
		<-events
	}
	var started app.TaskStatus
	if err := json.Unmarshal(successful(t, session, "delegate_task", `{"task":"Summarise `+access.Token+`","title":"Summary","mode":"wait","timeoutMs":20000,"clientRequestId":"req-1"}`), &started); err != nil ||
		started.Status != chat.StatusDone || started.WorkState != chat.WorkResultAvailable || started.Result != "child result" || !started.Delivered || started.Harness != "fake" {
		t.Fatalf("delegate = %+v, %v", started, err)
	}
	running, done := <-events, <-events
	if running.CallID != "delegate-"+started.TaskID || running.Kind != "mcp" || running.ToolName != delegateToolName || running.Status != "Running" || done.Status != "Done" || done.CallID != running.CallID ||
		strings.Contains(running.Arguments, access.Token) || !strings.Contains(running.Arguments, "Summary") {
		t.Fatalf("activity %+v -> %+v", running, done)
	}
	// The task belongs to the calling run's thread and run.
	task, err := f.subs.Get(t.Context(), started.TaskID)
	if err != nil || task.ParentThreadID != thread.ID || task.ParentRunID != "parent-run" || task.Title != "Summary" {
		t.Fatalf("task = %+v, %v", task, err)
	}
	var again app.TaskStatus
	if err := json.Unmarshal(successful(t, session, "delegate_task", `{"task":"other","clientRequestId":"req-1"}`), &again); err != nil || !again.Duplicate || again.TaskID != started.TaskID {
		t.Fatalf("repeated request = %+v, %v", again, err)
	}
	if retry, end := <-events, <-events; retry.CallID == running.CallID || end.CallID != retry.CallID {
		t.Fatal("duplicate request reused the original delegation marker")
	}
	var dispatched app.TaskStatus
	input := viaCallTool(delegateToolName, `{"task":"Review","mode":"wait","timeoutMs":20000}`)
	if err := json.Unmarshal(successful(t, session, "call_tool", input), &dispatched); err != nil {
		t.Fatal(err)
	}
	if start, end := <-events, <-events; start.CallID != "delegate-"+dispatched.TaskID || end.CallID != start.CallID || start.ToolName != delegateToolName {
		t.Fatal("dispatched delegation did not retain the task UUID")
	}
	var status app.TaskStatus
	if err := json.Unmarshal(successful(t, session, "task_status", `{"taskId":"`+started.TaskID+`"}`), &status); err != nil || status.Status != chat.StatusDone || status.Result != "" || status.Summary != "child result" {
		t.Fatalf("status = %+v, %v", status, err)
	}
	var cancelled app.TaskCancel
	if err := json.Unmarshal(successful(t, session, "call_tool", viaCallTool(taskCancelToolName, `{"taskId":"`+started.TaskID+`"}`)), &cancelled); err != nil || cancelled.Cancelled || cancelled.Status != chat.StatusDone {
		t.Fatalf("cancel of a finished task = %+v, %v", cancelled, err)
	}

	// Refusals keep the common error shape, with a reason.
	if got := refused(t, call(t, session, "delegate_task", `{"task":"x","target":{"harness":"offline"}}`)); got.Reason != chat.ReasonProviderUnavailable || got.Code != "unavailable" || got.Message == "" {
		t.Fatalf("offline target = %+v", got)
	}
	if got := refused(t, call(t, session, "task_status", `{"taskId":"nope"}`)); got.Reason != chat.ReasonTaskNotFound || got.Code != "not_found" {
		t.Fatalf("unknown task = %+v", got)
	}
	if bad := call(t, session, "delegate_task", `{"title":"no task"}`); !bad.IsError {
		t.Fatal("a delegate call without a task ran")
	}

	// A sub-agent run has none of them, listed or called, directly or dispatched.
	child, _ := f.granted(t, ai.GrantOptions{SkillMode: ai.SkillModeManual, Depth: 1, Delegation: true, ThreadID: task.ChildThreadID}, false, nil)
	childTools := catalog(t, child)
	for _, tool := range delegationTools {
		if childTools[tool] != "" {
			t.Fatalf("a sub-agent lists %s", tool)
		}
		for path, result := range map[string]*sdk.CallToolResult{
			"direct":   call(t, child, strings.TrimPrefix(tool, "edzet_"), `{"task":"nested","taskId":"`+started.TaskID+`"}`),
			"dispatch": call(t, child, "call_tool", viaCallTool(tool, `{"task":"nested","taskId":"`+started.TaskID+`"}`)),
		} {
			if got := refused(t, result); got.Reason != chat.ReasonDepthLimit || got.Code != "validation" {
				t.Fatalf("sub-agent %s call of %s = %+v", path, tool, got)
			}
		}
	}
	if listed := found(t, child, `{"query":"delegate task sub-agent"}`); contains(listed, delegateToolName) {
		t.Fatalf("a sub-agent finds %v", listed)
	}
	// It can still read chat threads of its project.
	successful(t, child, "call_tool", viaCallTool(threadTools[0], `{}`))
	if tasks, _ := f.subs.List(t.Context(), thread.ID); len(tasks) != 2 { // One direct and one dispatched delegation.
		t.Fatalf("%d tasks after the refused calls", len(tasks))
	}

	// A read-only run may read its tasks and nothing more.
	readOnly, _ := f.granted(t, ai.GrantOptions{Delegation: true, ThreadID: thread.ID}, true, nil)
	wantTools(t, catalog(t, readOnly), append([]string{capabilitiesToolName, taskStatusToolName}, hybridRead...)...)
	if text := errorText(t, call(t, readOnly, "call_tool", viaCallTool(delegateToolName, `{"task":"x"}`))); !strings.Contains(text, "read-only") {
		t.Fatalf("read-only delegate: %s", text)
	}
	successful(t, readOnly, "task_status", `{"taskId":"`+started.TaskID+`"}`)
}

func TestChatThreadToolsStayInTheirProject(t *testing.T) {
	t.Parallel()
	f := delegationLoopback(t)
	ctx := t.Context()
	first, err := f.w.GetOpenFolder(ctx)
	if err != nil {
		t.Fatal(err)
	}
	imported, err := f.chats.ImportLegacyChats(ctx, []chat.LegacyConversation{{SourceKey: "edzet.chat.v1.a", ProjectID: first.Workspace.ID, Messages: []chat.LegacyMessage{
		{Role: "user", Text: "First question"},
		{Role: "assistant", Text: strings.Repeat("ހ", 12<<10), Harness: "claude",
			Activity: json.RawMessage(`[{"kind":"mcp","callId":"c","toolName":"edzet_update_settings","arguments":"{\"apiKey\":\"sk-live-12345\",\"note\":\"Bearer abcdef123456\"}","status":"Done"}]`)},
	}}})
	if err != nil || imported.Imported != 1 {
		t.Fatalf("import = %+v, %v", imported, err)
	}
	threadA := imported.Items[0].ThreadID
	second, err := f.w.OpenFolder(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	threadB, err := f.chats.CreateThread(ctx, chat.CreateThreadRequest{ProjectID: second.Workspace.ID, Title: "In the second folder"})
	if err != nil {
		t.Fatal(err)
	}

	// A chat run defaults to its own project and can also read threads from
	// any other visible sidebar folder.
	run, _ := f.granted(t, ai.GrantOptions{ThreadID: threadB.ID}, false, nil)
	var list threadList
	if err := json.Unmarshal(successful(t, run, "list_chat_threads", `{}`), &list); err != nil || len(list.Items) != 1 ||
		list.Items[0].ID != threadB.ID || !list.Items[0].Current {
		t.Fatalf("own project list = %+v, %v", list, err)
	}
	// Cross-project visible sidebar folder list and read succeed.
	list = threadList{}
	if err := json.Unmarshal(successful(t, run, "list_chat_threads", `{"projectId":"`+first.Workspace.ID+`"}`), &list); err != nil ||
		len(list.Items) != 1 || list.Items[0].ID != threadA || list.Items[0].Current {
		t.Fatalf("cross-project sidebar list = %+v, %v", list, err)
	}
	var read threadRead
	if err := json.Unmarshal(successful(t, run, "read_chat_thread", `{"threadId":"`+threadA+`"}`), &read); err != nil || read.Thread.ID != threadA || len(read.Messages) != 2 {
		t.Fatalf("cross-project sidebar read = %+v, %v", read, err)
	}
	read = threadRead{}
	if err := json.Unmarshal(successful(t, run, "read_chat_thread", `{"threadId":"`+threadB.ID+`"}`), &read); err != nil || read.Thread.ID != threadB.ID || len(read.Messages) != 0 {
		t.Fatalf("own thread = %+v, %v", read, err)
	}
	// Archived threads are excluded by default and included with includeArchived.
	archivedThread, err := f.chats.CreateThread(ctx, chat.CreateThreadRequest{ProjectID: second.Workspace.ID, Title: "Archived chat"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.chats.ArchiveThread(ctx, archivedThread.ID, true); err != nil {
		t.Fatal(err)
	}
	list = threadList{}
	if err := json.Unmarshal(successful(t, run, "list_chat_threads", `{}`), &list); err != nil || len(list.Items) != 1 {
		t.Fatalf("without includeArchived = %+v, %v", list, err)
	}
	list = threadList{}
	if err := json.Unmarshal(successful(t, run, "list_chat_threads", `{"includeArchived":true}`), &list); err != nil || len(list.Items) != 2 {
		t.Fatalf("with includeArchived = %+v, %v", list, err)
	}

	// A read-only run, such as an inline action, reads the folders on screen.
	inline, revoke := f.loop.Grant(ctx, true, nil, nil)
	defer revoke()
	session := overHTTP(t, inline.URL, inline.Token)
	list = threadList{}
	if err := json.Unmarshal(successful(t, session, "call_tool", viaCallTool(threadTools[0], `{"projectId":"`+first.Workspace.ID+`"}`)), &list); err != nil ||
		len(list.Items) != 1 || list.Items[0].ID != threadA || list.Items[0].Current || list.Items[0].MessageCount != 2 {
		t.Fatalf("sidebar folder list = %+v, %v", list, err)
	}
	read = threadRead{}
	if err := json.Unmarshal(successful(t, session, "call_tool", viaCallTool(threadTools[1], `{"threadId":"`+threadA+`"}`)), &read); err != nil || len(read.Messages) != 2 {
		t.Fatalf("read = %+v, %v", read, err)
	}
	reply := read.Messages[0]
	if reply.Role != "assistant" || !reply.Truncated || len(reply.Text) > threadMessageBytes || len(reply.Activity) != 0 || read.Messages[1].Text != "First question" {
		t.Fatalf("reply = %d bytes truncated=%v activity=%s", len(reply.Text), reply.Truncated, reply.Activity)
	}
	// Activity comes only on request, and redacted.
	raw := successful(t, session, "call_tool", viaCallTool(threadTools[1], `{"threadId":"`+threadA+`","includeActivity":true,"limit":1}`))
	read = threadRead{}
	if err := json.Unmarshal(raw, &read); err != nil || len(read.Messages) != 1 || read.NextCursor == "" || !strings.Contains(string(read.Messages[0].Activity), "edzet_update_settings") {
		t.Fatalf("read with activity = %s, %v", raw, err)
	}
	for _, secret := range []string{"sk-live-12345", "abcdef123456"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("activity leaks %s", secret)
		}
	}
	older := threadRead{}
	if err := json.Unmarshal(successful(t, session, "call_tool", viaCallTool(threadTools[1], `{"threadId":"`+threadA+`","cursor":"`+read.NextCursor+`"}`)), &older); err != nil ||
		len(older.Messages) != 1 || older.Messages[0].Role != "user" || older.NextCursor != "" {
		t.Fatalf("second page = %+v, %v", older, err)
	}
	for _, bad := range []string{`{"threadId":"missing"}`, `{"threadId":"` + threadA + `","limit":51}`} {
		if result := call(t, session, "call_tool", viaCallTool(threadTools[1], bad)); !result.IsError {
			t.Fatalf("read %s succeeded", bad)
		}
	}

	// A folder taken off the sidebar is out of reach, with its chats, for both
	// chat runs and read-only sessions.
	if err := f.w.RemoveFolderCard(ctx, first.Path); err != nil {
		t.Fatal(err)
	}
	for _, s := range []*sdk.ClientSession{run, session} {
		for _, args := range []string{viaCallTool(threadTools[0], `{"projectId":"`+first.Workspace.ID+`"}`), viaCallTool(threadTools[1], `{"threadId":"`+threadA+`"}`)} {
			if result := call(t, s, "call_tool", args); !result.IsError {
				t.Fatalf("a removed folder's chats were read: %s", args)
			}
		}
	}
}

func TestDelegationMCPIllustrationAndSkills(t *testing.T) {
	t.Parallel()
	f := delegationLoopback(t)
	ctx := t.Context()
	thread := f.thread(t)
	session, _ := f.granted(t, ai.GrantOptions{
		SkillMode:     ai.SkillModeAuto,
		FilterSkills:  true,
		AllowedSkills: []string{"presentation-designer"},
		Delegation:    true,
		ThreadID:      thread.ID,
		RunID:         "parent-run",
	}, false, nil)

	var caps app.Capabilities
	if err := json.Unmarshal(successful(t, session, "orchestrator_capabilities", `{}`), &caps); err != nil {
		t.Fatalf("capabilities: %v", err)
	}
	if !slices.Contains(caps.Roles, "illustration") {
		t.Fatalf("capabilities roles = %v, missing illustration", caps.Roles)
	}
	if len(caps.Harnesses) == 0 || !caps.Harnesses[0].Vector {
		t.Fatalf("capabilities harnesses = %+v, want vector=true", caps.Harnesses)
	}

	var status app.TaskStatus
	raw := successful(t, session, "delegate_task", `{"role":"illustration","task":"Draw a compass SVG","skills":["presentation-designer","unloaded-skill"],"mode":"wait","timeoutMs":15000}`)
	if err := json.Unmarshal(raw, &status); err != nil {
		t.Fatalf("delegate_task illustration: %v (%s)", err, raw)
	}
	if status.Role != "illustration" || status.Status != chat.StatusDone {
		t.Fatalf("illustration status = %+v", status)
	}
	childThread, err := f.chats.GetThread(ctx, status.ChildThreadID)
	if err != nil {
		t.Fatal(err)
	}
	if childThread.SkillNames == nil || !slices.Equal(*childThread.SkillNames, []string{"presentation-designer"}) {
		t.Fatalf("childThread.SkillNames = %v, want [presentation-designer]", childThread.SkillNames)
	}
}
