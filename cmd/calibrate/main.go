// calibrate evaluates the BehavioralScorer against a labeled corpus and
// optionally searches for optimal signal weights.
//
// Usage:
//
//	go run ./cmd/calibrate [--optimize]
//	  [--human testdata/behavioral/human_corpus.jsonl]
//	  [--bot   testdata/behavioral/bot_corpus.jsonl]
//	  [--threshold 0.70]
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"sort"

	"github.com/lsdc/lsdc/internal/validator"
)

type entry struct {
	Label   string                    `json:"label"`
	Samples []validator.BehavioralSample `json:"samples"`
}

func main() {
	humanPath := flag.String("human", "testdata/behavioral/human_corpus.jsonl", "human corpus JSONL")
	botPath   := flag.String("bot",   "testdata/behavioral/bot_corpus.jsonl",   "bot corpus JSONL")
	threshold := flag.Float64("threshold", 0.70, "fraud-score decision threshold")
	optimize  := flag.Bool("optimize", false, "grid-search for best signal weights")
	flag.Parse()

	humans, err := loadCorpus(*humanPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load human corpus: %v\n", err)
		os.Exit(1)
	}
	bots, err := loadCorpus(*botPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load bot corpus: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("Behavioral Scorer Calibration Report\n")
	fmt.Printf("-------------------------------------\n")
	fmt.Printf("Corpus: %d human, %d bot\n\n", len(humans), len(bots))

	w := validator.DefaultWeights()
	report(w, humans, bots, *threshold)

	if *optimize {
		fmt.Println("\n-- Grid search (step=0.05, weights sum to 1.0) --")
		best, bestAUC := gridSearch(humans, bots)
		fmt.Printf("Best AUC: %.4f\n", bestAUC)
		fmt.Printf("Best weights: curvature=%.2f fitts=%.2f accel=%.2f pause=%.2f\n",
			best.Curvature, best.Fitts, best.Accel, best.Pause)
		fmt.Printf("\nYAML snippet:\n")
		fmt.Printf("  behavioral_weight_curvature: %.2f\n", best.Curvature)
		fmt.Printf("  behavioral_weight_fitts:     %.2f\n", best.Fitts)
		fmt.Printf("  behavioral_weight_accel:     %.2f\n", best.Accel)
		fmt.Printf("  behavioral_weight_pause:     %.2f\n", best.Pause)
		fmt.Println("\nWith best weights:")
		report(best, humans, bots, *threshold)
	}
}

func report(w validator.BehavioralWeights, humans, bots []entry, threshold float64) {
	s := validator.NewBehavioralScorer(w)

	hScores := scoreAll(s, humans)
	bScores := scoreAll(s, bots)

	fmt.Printf("Weights: curvature=%.2f fitts=%.2f accel=%.2f pause=%.2f\n",
		w.Curvature, w.Fitts, w.Accel, w.Pause)
	printDist("Human", hScores)
	printDist("Bot  ", bScores)

	sep := mean(bScores) - mean(hScores)
	fmt.Printf("Separation (mean_bot - mean_human): %.4f\n", sep)

	auc := computeAUC(hScores, bScores)
	fmt.Printf("AUC: %.4f\n", auc)

	tp, fp, tn, fn := confusion(hScores, bScores, threshold)
	total := float64(tp + fp + tn + fn)
	prec := safeDivide(float64(tp), float64(tp+fp))
	rec  := safeDivide(float64(tp), float64(tp+fn))
	f1   := safeDivide(2*prec*rec, prec+rec)
	fmt.Printf("Confusion matrix at threshold=%.2f:\n", threshold)
	fmt.Printf("  TP=%-3d FP=%-3d TN=%-3d FN=%-3d   (total=%d)\n", tp, fp, tn, fn, int(total))
	fmt.Printf("  Precision=%.3f  Recall=%.3f  F1=%.3f\n", prec, rec, f1)
}

// ---------------------------------------------------------------------------
// Scoring helpers
// ---------------------------------------------------------------------------

func scoreAll(s validator.BehavioralScorer, entries []entry) []float64 {
	out := make([]float64, len(entries))
	for i, e := range entries {
		out[i] = s.Score(e.Samples)
	}
	return out
}

func printDist(label string, scores []float64) {
	mn := mean(scores)
	sd := stddev(scores, mn)
	mi, ma := scores[0], scores[0]
	for _, v := range scores[1:] {
		if v < mi {
			mi = v
		}
		if v > ma {
			ma = v
		}
	}
	fmt.Printf("  %s  mean=%.3f stddev=%.3f min=%.3f max=%.3f\n",
		label, mn, sd, mi, ma)
}

// confusion: bots above threshold = TP; humans above threshold = FP.
func confusion(hScores, bScores []float64, threshold float64) (tp, fp, tn, fn int) {
	for _, v := range bScores {
		if v > threshold {
			tp++
		} else {
			fn++
		}
	}
	for _, v := range hScores {
		if v > threshold {
			fp++
		} else {
			tn++
		}
	}
	return
}

// computeAUC computes the area under the ROC curve via trapezoidal integration.
// Higher fraud score = predicted bot.
func computeAUC(hScores, bScores []float64) float64 {
	// Collect all score thresholds.
	all := append(append([]float64{}, hScores...), bScores...)
	sort.Float64s(all)

	type point struct{ fpr, tpr float64 }
	var curve []point
	nH := float64(len(hScores))
	nB := float64(len(bScores))

	for _, thresh := range append([]float64{math.Inf(-1)}, append(all, math.Inf(1))...) {
		var tp, fp float64
		for _, v := range bScores {
			if v >= thresh {
				tp++
			}
		}
		for _, v := range hScores {
			if v >= thresh {
				fp++
			}
		}
		curve = append(curve, point{fp / nH, tp / nB})
	}

	// Sort by FPR ascending.
	sort.Slice(curve, func(i, j int) bool {
		if curve[i].fpr != curve[j].fpr {
			return curve[i].fpr < curve[j].fpr
		}
		return curve[i].tpr < curve[j].tpr
	})

	// Trapezoidal area.
	auc := 0.0
	for i := 1; i < len(curve); i++ {
		dx := curve[i].fpr - curve[i-1].fpr
		auc += dx * (curve[i].tpr + curve[i-1].tpr) / 2.0
	}
	return auc
}

// ---------------------------------------------------------------------------
// Grid search
// ---------------------------------------------------------------------------

func gridSearch(humans, bots []entry) (validator.BehavioralWeights, float64) {
	step := 0.05
	steps := int(math.Round(1.0/step)) + 1

	bestAUC := -1.0
	best := validator.DefaultWeights()

	for ci := 0; ci < steps; ci++ {
		c := float64(ci) * step
		for fi := 0; fi < steps; fi++ {
			f := float64(fi) * step
			for ai := 0; ai < steps; ai++ {
				a := float64(ai) * step
				p := 1.0 - c - f - a
				if p < 0 || p > 1 {
					continue
				}
				// Require all weights ≥ 0.05 so no signal is fully silenced.
				if c < 0.05 || f < 0.05 || a < 0.05 || p < 0.05 {
					continue
				}
				w := validator.BehavioralWeights{Curvature: c, Fitts: f, Accel: a, Pause: p}
				sc := validator.NewBehavioralScorer(w)
				hS := scoreAll(sc, humans)
				bS := scoreAll(sc, bots)
				auc := computeAUC(hS, bS)
				if auc > bestAUC {
					bestAUC = auc
					best = w
				}
			}
		}
	}
	return best, bestAUC
}

// ---------------------------------------------------------------------------
// Stats helpers
// ---------------------------------------------------------------------------

func mean(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := 0.0
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}

func stddev(v []float64, m float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := 0.0
	for _, x := range v {
		d := x - m
		s += d * d
	}
	return math.Sqrt(s / float64(len(v)))
}

func safeDivide(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return a / b
}

// ---------------------------------------------------------------------------
// I/O
// ---------------------------------------------------------------------------

func loadCorpus(path string) ([]entry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var out []entry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var e entry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			return nil, fmt.Errorf("parse line: %w", err)
		}
		out = append(out, e)
	}
	return out, sc.Err()
}
