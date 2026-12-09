package benchmark

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func arenaRun(id string, models int) *storedRun {
	run := &storedRun{ID: id, Config: RunConfig{Tasks: []TaskKind{TaskWriting}}, Items: writingItems()}
	for i := range models {
		target := Target{Harness: "h", Model: "secret-model-" + string(rune('a'+i))}
		run.Config.Targets = append(run.Config.Targets, target)
		for _, item := range run.Items {
			run.Results = append(run.Results, ItemResult{TargetKey: target.Key(), ItemID: item.ID, Task: TaskWriting, Output: "ޖަވާބު"})
		}
	}
	return run
}

func TestBuildPairsDeterministicAndBalanced(t *testing.T) {
	a, b := arenaRun("run-1", 2), arenaRun("run-1", 2)
	buildPairs(a)
	buildPairs(b)
	if !reflect.DeepEqual(a.Pairs, b.Pairs) || len(a.Pairs) != 6 {
		t.Fatalf("pairs differ or wrong count: %d", len(a.Pairs))
	}
	sideA := map[string]int{}
	for _, p := range a.Pairs {
		sideA[p.A]++
	}
	for key, n := range sideA {
		if n != 3 {
			t.Errorf("%s was side A %d times", key, n)
		}
	}
	before := len(a.Pairs)
	buildPairs(a)
	if len(a.Pairs) != before {
		t.Error("rebuilding duplicated pairs")
	}
	big := arenaRun("run-2", 6)
	buildPairs(big)
	if len(big.Pairs) != maxArenaPairs {
		t.Errorf("cap: %d", len(big.Pairs))
	}
	perItem := map[string]int{}
	for _, p := range big.Pairs {
		perItem[p.ItemID]++
	}
	if len(perItem) != 6 {
		t.Errorf("items covered: %v", perItem)
	}
	one := arenaRun("run-3", 1)
	buildPairs(one)
	if len(one.Pairs) != 0 {
		t.Error("one model needs no pairs")
	}
}

func TestVotesBlindRevealAndElo(t *testing.T) {
	run := arenaRun("run-1", 2)
	buildPairs(run)
	data, _ := json.Marshal(arenaPairs(run))
	if strings.Contains(string(data), "secret-model") {
		t.Fatalf("unvoted pairs leak targets: %s", data)
	}
	first := run.Pairs[0]
	if err := recordVote(run, first.PairID, "left"); err == nil {
		t.Error("bad winner accepted")
	}
	if err := recordVote(run, "nope", VoteA); err == nil {
		t.Error("unknown pair accepted")
	}
	if err := recordVote(run, first.PairID, VoteA); err != nil {
		t.Fatal(err)
	}
	if err := recordVote(run, first.PairID, VoteB); err == nil {
		t.Error("second vote accepted")
	}
	view := arenaPairs(run)[0]
	if !view.Revealed || view.SideATargetKey != first.A || view.SideBLabel == "" {
		t.Errorf("not revealed: %+v", view)
	}
	stats := arenaStats(run)
	near(t, "winner elo", stats[first.A].elo, 1016)
	near(t, "loser elo", stats[first.B].elo, 984)
	if err := recordVote(run, run.Pairs[1].PairID, VoteTie); err != nil {
		t.Fatal(err)
	}
	if err := recordVote(run, run.Pairs[2].PairID, VoteBothBad); err != nil {
		t.Fatal(err)
	}
	s := arenaStats(run)[first.A]
	if s.wins != 1 || s.ties != 1 || s.losses != 0 || s.votes != 3 {
		t.Errorf("stats = %+v", s)
	}
	if !reflect.DeepEqual(arenaStats(run), arenaStats(run)) {
		t.Error("elo is not deterministic")
	}
	for _, card := range scorecards(run) {
		if card.ArenaVotes != 3 {
			t.Errorf("card votes = %d", card.ArenaVotes)
		}
	}
}
