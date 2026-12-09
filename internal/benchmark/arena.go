package benchmark

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
)

const (
	maxArenaPairs = 30
	baseElo       = 1000
	eloK          = 32
)

// storedPair is a pair as saved, which always knows its targets.
type storedPair struct {
	PairID string    `json:"pairId"`
	ItemID string    `json:"itemId"`
	A      string    `json:"a"`
	B      string    `json:"b"`
	Vote   ArenaVote `json:"vote,omitempty"`
	// Order is the position of the vote, so Elo replays the same way.
	Order int `json:"order,omitempty"`
}

func pairID(runID, itemID, x, y string) string {
	if y < x {
		x, y = y, x
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{runID, itemID, x, y}, "\x00")))
	return hex.EncodeToString(sum[:8])
}

// writingOutputs maps item id and target key to each non-empty writing answer.
func writingOutputs(run *storedRun) map[string]map[string]string {
	outputs := map[string]map[string]string{}
	for _, r := range run.Results {
		if r.Task != TaskWriting || r.Error != "" || strings.TrimSpace(r.Output) == "" {
			continue
		}
		if outputs[r.ItemID] == nil {
			outputs[r.ItemID] = map[string]string{}
		}
		outputs[r.ItemID][r.TargetKey] = r.Output
	}
	return outputs
}

// buildPairs adds blind pairs to the run, seeded by its id. Existing pairs are
// kept, and new ones are taken round-robin across prompts, preferring the
// matchups seen least, up to maxArenaPairs. Side A is given to whichever
// target has had it less.
func buildPairs(run *storedRun) {
	seed := sha256.Sum256([]byte(run.ID))
	random := rand.New(rand.NewPCG(binary.LittleEndian.Uint64(seed[:8]), binary.LittleEndian.Uint64(seed[8:16])))
	outputs := writingOutputs(run)

	have := map[string]bool{}
	matchups := map[[2]string]int{}
	sideA := map[string]int{} // times as side A minus times as side B
	matchup := func(x, y string) [2]string {
		if y < x {
			x, y = y, x
		}
		return [2]string{x, y}
	}
	for _, p := range run.Pairs {
		have[p.PairID] = true
		matchups[matchup(p.A, p.B)]++
		sideA[p.A]++
		sideA[p.B]--
	}

	type candidate struct{ itemID, x, y string }
	var queues [][]candidate
	for _, item := range run.Items {
		var keys []string
		for _, target := range run.Config.Targets {
			if _, ok := outputs[item.ID][target.Key()]; ok {
				keys = append(keys, target.Key())
			}
		}
		var queue []candidate
		for i := range keys {
			for j := i + 1; j < len(keys); j++ {
				if !have[pairID(run.ID, item.ID, keys[i], keys[j])] {
					queue = append(queue, candidate{item.ID, keys[i], keys[j]})
				}
			}
		}
		random.Shuffle(len(queue), func(i, j int) { queue[i], queue[j] = queue[j], queue[i] })
		if len(queue) > 0 {
			queues = append(queues, queue)
		}
	}
	var added []storedPair
	for len(run.Pairs)+len(added) < maxArenaPairs {
		took := false
		for q := range queues {
			if len(queues[q]) == 0 || len(run.Pairs)+len(added) >= maxArenaPairs {
				continue
			}
			best := 0
			for i, c := range queues[q] {
				if matchups[matchup(c.x, c.y)] < matchups[matchup(queues[q][best].x, queues[q][best].y)] {
					best = i
				}
			}
			c := queues[q][best]
			queues[q] = slices.Delete(queues[q], best, best+1)
			a, b := c.x, c.y
			if sideA[a] > sideA[b] || (sideA[a] == sideA[b] && random.IntN(2) == 1) {
				a, b = b, a
			}
			sideA[a]++
			sideA[b]--
			matchups[matchup(a, b)]++
			added = append(added, storedPair{PairID: pairID(run.ID, c.itemID, a, b), ItemID: c.itemID, A: a, B: b})
			took = true
		}
		if !took {
			break
		}
	}
	random.Shuffle(len(added), func(i, j int) { added[i], added[j] = added[j], added[i] })
	run.Pairs = append(run.Pairs, added...)
}

// recordVote stores the writer's verdict. A pair is voted once, because its
// targets are revealed afterwards.
func recordVote(run *storedRun, id string, winner ArenaVote) error {
	switch winner {
	case VoteA, VoteB, VoteTie, VoteBothBad:
	default:
		return invalid(`vote must be "a", "b", "tie" or "both_bad"`)
	}
	order := 0
	for _, p := range run.Pairs {
		order = max(order, p.Order)
	}
	for i := range run.Pairs {
		if run.Pairs[i].PairID != id {
			continue
		}
		if run.Pairs[i].Vote != "" {
			return invalid("this pair already has a vote")
		}
		run.Pairs[i].Vote, run.Pairs[i].Order = winner, order+1
		return nil
	}
	return notFound("arena pair not found")
}

type arenaStat struct {
	elo                       float64
	wins, losses, ties, votes int
}

// arenaStats replays the votes in the order cast. "both_bad" counts as a vote
// but moves no rating and gives nobody a win, loss or tie.
func arenaStats(run *storedRun) map[string]*arenaStat {
	stats := map[string]*arenaStat{}
	get := func(key string) *arenaStat {
		if stats[key] == nil {
			stats[key] = &arenaStat{elo: baseElo}
		}
		return stats[key]
	}
	voted := slices.DeleteFunc(slices.Clone(run.Pairs), func(p storedPair) bool { return p.Vote == "" })
	slices.SortStableFunc(voted, func(x, y storedPair) int { return cmp.Compare(x.Order, y.Order) })
	for _, p := range voted {
		a, b := get(p.A), get(p.B)
		a.votes++
		b.votes++
		var score float64
		switch p.Vote {
		case VoteA:
			score = 1
			a.wins++
			b.losses++
		case VoteB:
			score = 0
			b.wins++
			a.losses++
		case VoteTie:
			score = 0.5
			a.ties++
			b.ties++
		default:
			continue
		}
		expected := 1 / (1 + math.Pow(10, (b.elo-a.elo)/400))
		delta := eloK * (score - expected)
		a.elo += delta
		b.elo -= delta
	}
	return stats
}

func targetLabel(t Target) string {
	label := cmp.Or(t.ModelLabel, t.Model, "Default")
	if provider := cmp.Or(t.HarnessLabel, t.Harness); provider != "" {
		label = provider + " · " + label
	}
	if t.Effort != "" {
		label += " (" + t.Effort + ")"
	}
	return label
}

// arenaPairs is the public view of the pairs, hiding who wrote what until a
// pair is voted.
func arenaPairs(run *storedRun) []ArenaPair {
	items := map[string]Item{}
	for _, item := range run.Items {
		items[item.ID] = item
	}
	labels := map[string]string{}
	for _, target := range run.Config.Targets {
		labels[target.Key()] = targetLabel(target)
	}
	outputs := writingOutputs(run)
	pairs := make([]ArenaPair, 0, len(run.Pairs))
	for _, p := range run.Pairs {
		item := items[p.ItemID]
		view := ArenaPair{PairID: p.PairID, ItemID: p.ItemID, PromptTitle: item.Title, PromptText: item.Input,
			Register: item.Register, SideAText: outputs[p.ItemID][p.A], SideBText: outputs[p.ItemID][p.B], Vote: p.Vote}
		if p.Vote != "" {
			view.Revealed = true
			view.SideATargetKey, view.SideBTargetKey = p.A, p.B
			view.SideALabel, view.SideBLabel = labels[p.A], labels[p.B]
		}
		pairs = append(pairs, view)
	}
	return pairs
}
