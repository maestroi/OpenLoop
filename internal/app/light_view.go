package app

import (
	"fmt"
	"path/filepath"
	"slices"

	"openloop/internal/redact"
)

// lightView is a light run as the web page shows it: what it did, step by step, and what each round found.
type lightView struct {
	Line  string          `json:"line"` // the run in a few words
	Round int             `json:"round"`
	Max   int             `json:"max"`
	End   string          `json:"end,omitempty"` // "met", or why it stopped
	Parts []string        `json:"parts,omitempty"`
	Part  int             `json:"part"`
	Steps []lightStepView `json:"steps"`
}

type lightStepView struct {
	Kind   string           `json:"kind"` // build | round | fix | checks
	N      int              `json:"n,omitempty"`
	Part   int              `json:"part"`
	Start  int64            `json:"start,omitempty"`
	End    int64            `json:"end,omitempty"`
	State  string           `json:"state"` // running | done | cut
	Faults []lightFaultView `json:"faults"`
	Pics   []string         `json:"pics"`
	Left   []leftFault      `json:"left,omitempty"` // reported and dropped, with the reason
	Blind  bool             `json:"blind,omitempty"`
	Note   string           `json:"note,omitempty"` // a round from before the steps were kept
}

type lightFaultView struct {
	Text  string `json:"text"`
	State string `json:"state"` // open | later | fixing | fixed | back
}

func lightViewOf(repo string, running bool) *lightView {
	st := loadLight(repo)
	if st.Base == "" || fileExists(repo+"/PLAN.md") {
		return nil
	}
	v := &lightView{Round: st.Round, Max: lightMaxRounds, Part: st.Part, Parts: goalMode(repo).Parts, End: redact.RedactBare(st.End), Steps: []lightStepView{}}
	kept := 0
	for _, s := range st.Steps {
		if s.Kind == "round" {
			kept++
		}
	}
	for i := 0; i < len(st.Rounds)-kept; i++ {
		v.Steps = append(v.Steps, lightStepView{Kind: "round", N: i + 1, State: "done", Note: st.Rounds[i], Faults: []lightFaultView{}, Pics: []string{}})
	}
	for i, s := range st.Steps {
		sv := lightStepView{Kind: s.Kind, N: s.N, Part: s.Part, Start: s.Start, End: s.End, State: "done", Blind: s.Blind, Faults: []lightFaultView{}, Pics: []string{}}
		if s.End == 0 {
			sv.State = "cut"
			if running && i == len(st.Steps)-1 {
				sv.State = "running"
			}
		}
		for k, f := range s.Faults {
			if k < len(s.Texts) {
				sv.Faults = append(sv.Faults, lightFaultView{redact.RedactBare(s.Texts[k]), faultState(st, i, f, running)})
			}
		}
		for _, l := range s.Left {
			sv.Left = append(sv.Left, leftFault{redact.RedactBare(l.Text), redact.RedactBare(l.Why)})
		}
		if s.Pics != "" {
			for _, p := range lightPics(filepath.Join(evidenceRoot(repo), filepath.Clean("/"+s.Pics))) {
				if filepath.Ext(p) != ".txt" {
					sv.Pics = append(sv.Pics, filepath.Join(s.Pics, filepath.Base(p)))
				}
			}
		}
		v.Steps = append(v.Steps, sv)
	}
	v.Line = v.line(st, running)
	return v
}

// faultState is what became of a fault in the steps after the one that found it.
func faultState(st *lightState, found, f int, running bool) string {
	if slices.Contains(st.Later, f) {
		return "later"
	}
	waited := st.Steps[found].Later // the rounds between then and its repair, in the last part, say nothing about it
	for _, s := range st.Steps[found+1:] {
		if waited {
			waited = s.Kind != "fix" || s.Part != st.Part
			continue
		}
		if (s.Kind == "round" || s.Kind == "checks") && s.End != 0 {
			if slices.Contains(s.Faults, f) {
				return "back"
			}
			return "fixed"
		}
	}
	if running {
		return "fixing"
	}
	return "open"
}

func (v *lightView) line(st *lightState, running bool) string {
	part := ""
	if len(v.Parts) > 1 {
		part = fmt.Sprintf("part %d of %d · ", v.Part+1, len(v.Parts))
	}
	switch {
	case v.End == "met":
		return "light · done"
	case v.End != "" && !running:
		return "light · stopped"
	case len(v.Steps) == 0:
		return "light"
	}
	switch s := v.Steps[len(v.Steps)-1]; s.Kind {
	case "build":
		return "light · " + part + "building"
	case "fix":
		return fmt.Sprintf("light · %sfixing what round %d found", part, v.Round)
	case "checks":
		return "light · running every check"
	default:
		return fmt.Sprintf("light · %sround %d of at most %d", part, s.N, v.Max)
	}
}
