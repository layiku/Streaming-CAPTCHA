package validator

import (
	"bufio"
	"encoding/json"
	"math"
	"os"
	"sort"
	"testing"
)

// ---------------------------------------------------------------------------
// BehavioralScorer tests
// ---------------------------------------------------------------------------

func TestBehavioralScorer_EmptySamples(t *testing.T) {
	s := NewBehavioralScorer(DefaultWeights())
	score := s.Score(nil)
	if score < 0 || score > 1 {
		t.Errorf("score out of range: %f", score)
	}
	// With < 3 samples: neutral score expected.
	if score != 0.5 {
		t.Errorf("expected 0.5 neutral score for empty input, got %f", score)
	}
}

func TestBehavioralScorer_OutputRange(t *testing.T) {
	s := NewBehavioralScorer(DefaultWeights())

	cases := [][]BehavioralSample{
		humanSamples(),
		botSamples(),
		minimalSamples(),
	}
	for i, samples := range cases {
		score := s.Score(samples)
		if score < 0 || score > 1 {
			t.Errorf("case %d: score %f out of [0,1]", i, score)
		}
	}
}

func TestBehavioralScorer_HumanVsBot(t *testing.T) {
	s := NewBehavioralScorer(DefaultWeights())
	humanScore := s.Score(humanSamples())
	botScore := s.Score(botSamples())
	// Bot score should be higher than human score.
	if botScore <= humanScore {
		t.Errorf("bot score (%.3f) should be > human score (%.3f)", botScore, humanScore)
	}
}

func TestBehavioralScorer_NoClick(t *testing.T) {
	s := NewBehavioralScorer(DefaultWeights())
	samples := []BehavioralSample{
		{T: 0, X: 0.1, Y: 0.1, EventType: "move"},
		{T: 100, X: 0.2, Y: 0.2, EventType: "move"},
		{T: 200, X: 0.3, Y: 0.3, EventType: "move"},
	}
	score := s.Score(samples)
	if score < 0 || score > 1 {
		t.Errorf("score out of range: %f", score)
	}
}

// ---------------------------------------------------------------------------
// Individual signal tests
// ---------------------------------------------------------------------------

func TestCurvatureEntropy_StraightLine(t *testing.T) {
	// Straight-line movement: low entropy = low "humanness".
	samples := []BehavioralSample{
		{T: 0, X: 0.0, Y: 0.0, EventType: "move"},
		{T: 100, X: 0.1, Y: 0.1, EventType: "move"},
		{T: 200, X: 0.2, Y: 0.2, EventType: "move"},
		{T: 300, X: 0.3, Y: 0.3, EventType: "move"},
		{T: 400, X: 0.4, Y: 0.4, EventType: "move"},
	}
	score := curvatureEntropy(samples)
	if score > 0.5 {
		t.Errorf("straight line curvature entropy = %.3f, want ≤ 0.5 (low humanness)", score)
	}
}

func TestCurvatureEntropy_CurvedPath(t *testing.T) {
	// Curved path should produce higher entropy than straight line.
	curved := []BehavioralSample{
		{T: 0, X: 0.1, Y: 0.5, EventType: "move"},
		{T: 80, X: 0.2, Y: 0.3, EventType: "move"},
		{T: 160, X: 0.4, Y: 0.2, EventType: "move"},
		{T: 240, X: 0.6, Y: 0.3, EventType: "move"},
		{T: 320, X: 0.7, Y: 0.5, EventType: "move"},
		{T: 400, X: 0.6, Y: 0.7, EventType: "move"},
	}
	straight := []BehavioralSample{
		{T: 0, X: 0.1, Y: 0.1, EventType: "move"},
		{T: 80, X: 0.2, Y: 0.2, EventType: "move"},
		{T: 160, X: 0.3, Y: 0.3, EventType: "move"},
		{T: 240, X: 0.4, Y: 0.4, EventType: "move"},
		{T: 320, X: 0.5, Y: 0.5, EventType: "move"},
		{T: 400, X: 0.6, Y: 0.6, EventType: "move"},
	}
	curvedH := curvatureEntropy(curved)
	straightH := curvatureEntropy(straight)
	if curvedH <= straightH {
		t.Errorf("curved entropy (%.3f) should be > straight (%.3f)", curvedH, straightH)
	}
}

func TestFittsDeviation_ZeroMovement(t *testing.T) {
	samples := []BehavioralSample{
		{T: 0, X: 0.5, Y: 0.5, EventType: "move"},
		{T: 100, X: 0.5, Y: 0.5, EventType: "click"},
	}
	score := fittsDeviation(samples)
	if score < 0 || score > 1 {
		t.Errorf("score out of range: %f", score)
	}
}

func TestAccelerationScore_ConstantSpeed(t *testing.T) {
	// Constant-speed path: low CV → high fraud score.
	samples := []BehavioralSample{
		{T: 0, X: 0.0, Y: 0.0, EventType: "move"},
		{T: 100, X: 0.1, Y: 0.0, EventType: "move"},
		{T: 200, X: 0.2, Y: 0.0, EventType: "move"},
		{T: 300, X: 0.3, Y: 0.0, EventType: "move"},
		{T: 400, X: 0.4, Y: 0.0, EventType: "move"},
		{T: 500, X: 0.5, Y: 0.0, EventType: "move"},
	}
	score := accelerationScore(samples)
	// Constant speed: CV ≈ 0 → score close to 1.
	if score < 0.8 {
		t.Errorf("constant speed: accelScore = %.3f, want ≥ 0.8", score)
	}
}

func TestPostClickPause_StopsAfterClick(t *testing.T) {
	samples := []BehavioralSample{
		{T: 0, X: 0.1, Y: 0.1, EventType: "move"},
		{T: 100, X: 0.3, Y: 0.3, EventType: "move"},
		{T: 200, X: 0.5, Y: 0.5, EventType: "click"},
		// No movement samples after click → human-like pause.
	}
	score := postClickPause(samples)
	if score > 0.3 {
		t.Errorf("stop-after-click: score = %.3f, want ≤ 0.3", score)
	}
}

// ---------------------------------------------------------------------------
// Test fixtures
// ---------------------------------------------------------------------------

// botSamples produces samples characteristic of a bot: perfectly straight line,
// constant speed, no post-click pause.
func botSamples() []BehavioralSample {
	samples := make([]BehavioralSample, 0, 12)
	for i := 0; i <= 9; i++ {
		samples = append(samples, BehavioralSample{
			T:         int64(i * 50),
			X:         float32(i) / 10.0,
			Y:         float32(i) / 10.0,
			EventType: "move",
		})
	}
	// Click immediately after last move point with no pause.
	samples = append(samples, BehavioralSample{T: 500, X: 1.0, Y: 1.0, EventType: "click"})
	// Continue moving after click (no pause).
	samples = append(samples, BehavioralSample{T: 510, X: 1.0, Y: 1.0, EventType: "move"})
	return samples
}

// minimalSamples produces the minimum set needed by the scorer.
func minimalSamples() []BehavioralSample {
	return []BehavioralSample{
		{T: 0, X: 0.1, Y: 0.2, EventType: "move"},
		{T: 100, X: 0.3, Y: 0.4, EventType: "move"},
		{T: 200, X: 0.5, Y: 0.5, EventType: "click"},
	}
}

// ---------------------------------------------------------------------------
// Corpus regression test
// ---------------------------------------------------------------------------

// corpusEntry mirrors the JSONL schema produced by cmd/calibrate/gen.
type corpusEntry struct {
	Label   string            `json:"label"`
	Samples []BehavioralSample `json:"samples"`
}

// TestBehavioralScorer_CorpusAUC loads the synthetic labeled corpus and asserts
// that the scorer achieves AUC ≥ 0.72 and mean separation ≥ 0.15.
// This serves as a regression gate: any scorer change that degrades
// discrimination will fail here.
func TestBehavioralScorer_CorpusAUC(t *testing.T) {
	const (
		humanPath  = "../../testdata/behavioral/human_corpus.jsonl"
		botPath    = "../../testdata/behavioral/bot_corpus.jsonl"
		minAUC     = 0.72
		minSep     = 0.15
	)

	hScores := loadAndScore(t, humanPath)
	bScores := loadAndScore(t, botPath)

	sep := meanF(bScores) - meanF(hScores)
	if sep < minSep {
		t.Errorf("separation=%.4f, want ≥ %.2f (mean_bot=%.3f mean_human=%.3f)",
			sep, minSep, meanF(bScores), meanF(hScores))
	}

	auc := corpusAUC(hScores, bScores)
	t.Logf("AUC=%.4f  separation=%.4f  human_mean=%.3f  bot_mean=%.3f",
		auc, sep, meanF(hScores), meanF(bScores))
	if auc < minAUC {
		t.Errorf("AUC=%.4f, want ≥ %.2f", auc, minAUC)
	}
}

func loadAndScore(t *testing.T, path string) []float64 {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Skipf("corpus not found (%s): %v", path, err)
	}
	defer f.Close()

	sc := NewBehavioralScorer(DefaultWeights())
	var scores []float64
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1<<20), 1<<20)
	for scanner.Scan() {
		var e corpusEntry
		if err := json.Unmarshal(scanner.Bytes(), &e); err != nil {
			t.Fatalf("parse corpus line: %v", err)
		}
		scores = append(scores, sc.Score(e.Samples))
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read corpus: %v", err)
	}
	return scores
}

func corpusAUC(hScores, bScores []float64) float64 {
	all := append(append([]float64{}, hScores...), bScores...)
	sort.Float64s(all)
	thresholds := append([]float64{math.Inf(-1)}, append(all, math.Inf(1))...)

	nH := float64(len(hScores))
	nB := float64(len(bScores))

	type pt struct{ fpr, tpr float64 }
	curve := make([]pt, 0, len(thresholds))
	for _, thr := range thresholds {
		var tp, fp float64
		for _, v := range bScores {
			if v >= thr {
				tp++
			}
		}
		for _, v := range hScores {
			if v >= thr {
				fp++
			}
		}
		curve = append(curve, pt{fp / nH, tp / nB})
	}
	sort.Slice(curve, func(i, j int) bool {
		if curve[i].fpr != curve[j].fpr {
			return curve[i].fpr < curve[j].fpr
		}
		return curve[i].tpr < curve[j].tpr
	})

	auc := 0.0
	for i := 1; i < len(curve); i++ {
		dx := curve[i].fpr - curve[i-1].fpr
		auc += dx * (curve[i].tpr + curve[i-1].tpr) / 2.0
	}
	return auc
}

func TestBehavioralScorer_MousemoveAliasMatchesMove(t *testing.T) {
	sc := NewBehavioralScorer(DefaultWeights())
	moveSeq := []BehavioralSample{
		{T: 0, X: 0.10, Y: 0.10, EventType: "move"},
		{T: 60, X: 0.22, Y: 0.14, EventType: "move"},
		{T: 130, X: 0.36, Y: 0.29, EventType: "move"},
		{T: 210, X: 0.46, Y: 0.44, EventType: "move"},
		{T: 300, X: 0.50, Y: 0.50, EventType: "click"},
	}
	aliasSeq := make([]BehavioralSample, len(moveSeq))
	copy(aliasSeq, moveSeq)
	for i := range aliasSeq {
		if aliasSeq[i].EventType == "move" {
			aliasSeq[i].EventType = "mousemove"
		}
	}

	gotMove := sc.Score(moveSeq)
	gotAlias := sc.Score(aliasSeq)
	if math.Abs(gotMove-gotAlias) > 1e-9 {
		t.Errorf("score mismatch: move=%.6f mousemove=%.6f", gotMove, gotAlias)
	}
}

func meanF(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := 0.0
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}
