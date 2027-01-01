package stagedrulematcher

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/poetic-systems/poem-core/pkg/demographicaltfilter"
	"github.com/poetic-systems/poem-core/pkg/demographicalts"
	"github.com/poetic-systems/poem-core/pkg/hashing"
	"github.com/poetic-systems/poem-core/pkg/match"
	"github.com/poetic-systems/poem-core/pkg/match/matchingrules"
	"github.com/poetic-systems/poem-core/pkg/normalization"
)

// expandKeys resolves RuleDemographic keys against the raw demographics. A key ending in "*" names a
// numbered family: "phone*" stands for the raw key "phone" and every "phone.N" (N all digits), in
// numeric order, so a rule can read an unbounded set of values without listing them. Sources number
// repeated values this way; "phoneType" is not part of the family. Other keys are returned as written.
func expandKeys(keys []string, raw map[string]string) []string {
	var out []string
	for _, k := range keys {
		base, ok := strings.CutSuffix(k, "*")
		if !ok {
			out = append(out, k)
			continue
		}
		if _, has := raw[base]; has {
			out = append(out, base)
		}
		type numbered struct {
			key string
			n   int
		}
		var nums []numbered
		for rk := range raw {
			digits, found := strings.CutPrefix(rk, base+".")
			if !found {
				continue
			}
			if n, err := strconv.Atoi(digits); err == nil && n >= 0 && digits[0] != '+' && digits[0] != '-' {
				nums = append(nums, numbered{rk, n})
			}
		}
		slices.SortFunc(nums, func(x, y numbered) int { return cmp.Or(cmp.Compare(x.n, y.n), cmp.Compare(x.key, y.key)) })
		for _, e := range nums {
			out = append(out, e.key)
		}
	}
	return out
}

// Matcher is a match.Matcher with the various fields that used to be in HashedDemographics
// to try to make the Match algorithm sufficiently general. It implements a matcher that checks
// stages. Each stage has a potentially empty list of previous stages that it requires.
// HashedDemographics is built up with per-rule hashes like rulematcher.go. Each stage is
// checked to see if there is any hash for it and if there is a match.
type Matcher struct {
	HashAlgorithm hashing.HashFunc
	HashLabels    bool
	Salt          []byte
	Encode        func([]byte) (string, error)
	MatchingRules *matchingrules.MatchingRules
}

func New(mr *matchingrules.MatchingRules, hashlabels bool, h hashing.HashFunc, s []byte, enc func([]byte) (string, error)) (*Matcher, error) {
	return &Matcher{
		HashAlgorithm: h,
		HashLabels:    hashlabels,
		Salt:          s,
		Encode:        enc,
		MatchingRules: mr,
	}, nil
}

func rvpLabelFn(sep string) func(prefix, lbl string) string {
	return func(prefix, lbl string) string {
		return fmt.Sprintf("%s%s%s", prefix, sep, lbl)
	}
}

func (m *Matcher) hashAndEncode(v string) (string, error) {
	hashbytes, err := m.HashAlgorithm(v, m.Salt)
	if err != nil {
		return "", fmt.Errorf("hashing error: %w", err)
	}
	hashv, err := m.Encode(hashbytes)
	if err != nil {
		return "", fmt.Errorf("encoding error: %w", err)
	}
	return hashv, nil
}

// HashDemographics creates HashedDemographics from Demographics by applying the Matcher's RuleSet
// Normalizations and hashing function. Only demographics identified in the RuleSet are set in the
// resulting HashedDemographics Hashes map.
func (m *Matcher) HashDemographics(raw *match.Demographics) (*match.HashedDemographics, error, error) {
	return m.HashStages(raw, nil)
}

// HashStages creates HashedDemographics from Demographics by applying the Matcher's RuleSet
// Normalizations and hashing function for the specified stages. If stageNames is nil or empty,
// all stages are used.
func (m *Matcher) HashStages(raw *match.Demographics, stageNames []string) (*match.HashedDemographics, error, error) {
	// walk the RuleSet tree collecting the demographic keys and Normlizations that need to be applied. Prefix
	// the Rule.Label to demographics so that hashes for different rules are mapped appropriately.

	flatrules, err := m.MatchingRules.GetRulesForStages(stageNames)
	if err != nil {
		return nil, nil, fmt.Errorf("unable to get rules for stages: %w", err)
	}

	hashErrors := make([]error, 0)
	hashes := map[string][]string{}
	labelhashes := map[string][]demographicaltfilter.RuleValuePartial{}
	for _, fmr := range flatrules {
		flatrule := fmr.Rule
		// a list of the rule inputs so far
		partials := make([]demographicaltfilter.RuleValuePartial, 0)
		componentspresent := 0

		for _, rd := range flatrule.Components {
			var alts []demographicalts.DemographicAlternative

			for _, demokey := range expandKeys(rd.Keys, raw.Raw) {
				v, ok := raw.Raw[demokey]
				if ok && len(v) > 0 {
					normv := v
					if rd.Normalizations != nil {
						var norm = normalization.Normalization(rd.Normalizations)
						with, ok := norm.(normalization.ContextualNormalization)
						if ok {
							norm = with.WithContext(normalization.AddressPartsContext(demokey, func(s string) (string, bool) {
								v, ok := raw.Raw[s]
								return v, ok
							}))
						}
						var err error
						normv, err = norm.Apply(v)
						if err != nil {
							hashErrors = append(hashErrors, fmt.Errorf("error normalizing %q for %q: %w", demokey, flatrule.Label, err))
							continue
						}
					}

					if len(normv) < 1 {
						// empty normalized values MUST NOT be compared. DO NOT hash them.
						// demographicalts as implemented here depend on the normalized value.
						continue
					}

					altFn := demographicalts.IdentityDemographicAlternativesFn
					if rd.Alternatives != nil {
						altFn = rd.Alternatives
					}

					demokeyalts := altFn(normv, rd.Label, rd.Limit)
					for _, dka := range demokeyalts {
						if len(dka.MayMatch) == 0 {
							dka.MayMatch = []string{rd.Label}
						}
						// NOTE: append each dka here so that our default MayMatch doesn't get lost
						alts = append(alts, dka)
					}
				}
			}

			seenalts := map[string][]string{}
			thiscomponentpresent := false
			// For each alt and each partial (if there are any) add a new partial
			newpartials := slices.Collect(func(yield func(demographicaltfilter.RuleValuePartial) bool) {
				for _, a := range alts {
					if a.Text == "" {
						// empty DemographicAlt values also MUST NOT be compared. DO NOT hash them.
						continue
					}
					altlist, found := seenalts[a.Label]
					if !found {
						altlist = make([]string, 0)
					}
					if slices.Contains(altlist, a.Text) {
						// no need to create a duplicate
						continue
					}

					yieldPartial := func(rvp *demographicaltfilter.RuleValuePartial) bool {
						// If the rule has a Filter, check the Filter. If it returns false,
						// just continue collecting ignoring this RuleValuePartial
						if flatrule.Filter != nil && !flatrule.Filter.Filter(rvp) {
							// return true to indicate that we can continue
							// rather than stopping the collection of RuleValuePartials
							return true
						}

						// record that we've now seen this combination of Label and Text
						// for at least one partial that wasn't filtered out
						altlist = append(altlist, a.Text)
						seenalts[a.Label] = altlist

						thiscomponentpresent = true

						return yield(*rvp)
					}

					// NOTE: a.Label here is the DemographicAlt label, not just the component label.
					// This presents multiple challenges for us:
					//   1. a.Label isn't available in the Match() method where we don't have the actual
					//      demographics
					//   2. a.Label isn't unique, many DemographicAlt values may share it
					//
					// We address these challenges by storing all of the hashes for a label in a list and
					// by passing the RuleValuePartials in a similar list in HashDemographics.Aux. This
					// allows us to determine if the comp hashes are intended to be a blocking or a fully
					// matching comparison.
					// NOTE: the RuleValuePartial labels are also used to generate the keys in
					// HashDemographics. We do not want duplicates. If two rules generate the same label
					// they also depend on the same components and DemographicAlts, therefore they have the
					// same value. Rules with the same components are discouraged.
					// NOTE: if BlockingAlt is true, this demographic alt may only be used for a potential
					// match, not a conclusive match.

					// Populate MatchLabels []string in RuleValuePartial using the labels that the
					// DemographicAlternativesFn says the alternative may match.
					// This will result in a profusion of rule labels (cartesian product of each
					// alternative's acceptable matches) but these don't go over the wire, so it should be
					// workable.

					labelFn := rvpLabelFn("%")
					if len(partials) == 0 {
						rvplabel := labelFn(flatrule.Label, a.Label)
						if !yieldPartial(&demographicaltfilter.RuleValuePartial{
							Stage: fmr.Stage,
							Label: rvplabel,
							MatchLabels: slices.Collect(func(yield func(string) bool) {
								for _, ml := range a.MayMatch {
									if !yield(labelFn(flatrule.Label, ml)) {
										return
									}
								}
							}),
							Value:        a.Text,
							BlockingAlt:  a.Score == math.MaxInt16,
							IsConstraint: flatrule.IsConstraint,
							Alts:         []demographicalts.DemographicAlternative{a},
						}) {
							return
						}
					} else {
						labelFn = rvpLabelFn(":")
						for _, p := range partials {
							rvplabel := labelFn(p.Label, a.Label)
							if !yieldPartial(&demographicaltfilter.RuleValuePartial{
								Stage: fmr.Stage,
								Label: rvplabel,
								MatchLabels: slices.Collect(func(yield func(string) bool) {
									for _, ml := range a.MayMatch {
										for _, pmm := range p.MatchLabels {
											if !yield(labelFn(pmm, ml)) {
												return
											}
										}
									}
								}),
								Value:        fmt.Sprintf("%s|%s", p.Value, a.Text),
								BlockingAlt:  p.BlockingAlt || a.Score == math.MaxInt16,
								IsConstraint: flatrule.IsConstraint,
								Alts:         slices.Concat(p.Alts, []demographicalts.DemographicAlternative{a}),
							}) {
								return
							}
						}
					}
				}
			})

			if thiscomponentpresent {
				componentspresent++
				partials = newpartials
			} else {
				// no trustworthy values for the component means we must abandon the rule
				// stop iterating through flatrule.Components
				break
			}
		}

		if componentspresent != len(flatrule.Components) {
			// don't add hashes for rules that didn't have all of their components
			continue
		}

		for _, p := range partials {
			hashv, err := m.hashAndEncode(p.Value)
			if err != nil {
				hashErrors = append(hashErrors, fmt.Errorf("error hashing %q for %q: %w", p.Label, flatrule.Label, err))
				continue
			}

			hashkey := p.Label
			if m.HashLabels {
				hashkey, err = m.hashAndEncode(p.Label)
				if err != nil {
					hashErrors = append(hashErrors, fmt.Errorf("error hashing key %q for %q: %w", p.Label, flatrule.Label, err))
					continue
				}
			}
			labelhashes[hashkey] = append(labelhashes[hashkey], p)

			existing, ok := hashes[hashkey]
			if !ok {
				existing = make([]string, 0)
			}
			if !slices.Contains(existing, hashv) {
				existing = append(existing, hashv)
				hashes[hashkey] = existing
			}
		}
	}

	return &match.HashedDemographics{
		Matcher: m,
		Hashes:  hashes,
		Aux:     labelhashes,
	}, errors.Join(hashErrors...), nil
}

func (m *Matcher) Match(calc, comp *match.HashedDemographics) (*match.MatchResult, error) {
	ruledetail := make(map[string]bool)
	constraintdetail := make(map[string]bool)
	stagedetail := make(map[string]bool)
	matchedStages := make(map[string]bool)
	blockingMatchedStages := make(map[string]bool)
	knownStages := make(map[string]bool)
	constraintViolatedStages := make(map[string]bool)

	// calc.Aux carries the Matcher-specific and data dependent information about the hashes
	// generated by the stages and rules.
	labelhashes, ok := calc.Aux.(map[string][]demographicaltfilter.RuleValuePartial)
	if !ok {
		labelhashes = map[string][]demographicaltfilter.RuleValuePartial{}
	}

	// 1. Identify which rules matched, failed, or are unknown based on presence in comp.Hashes
	for labelhash := range calc.Hashes {
		partials, ok := labelhashes[labelhash]
		if !ok {
			// This should not occur!
			return nil, fmt.Errorf("no RuleValue information for calculated hash %q", labelhash)
		}

		comphashes, existsInComp := comp.Hashes[labelhash]
		if !existsInComp {
			// The sender sent nothing for this label
			continue
		}

		matchedInComp := false
		// for the partials that apply to this label hash
		for _, p := range partials {
			partialmatched := false
			// loop over the match labels
			for _, ml := range p.MatchLabels {
				var err error
				hashkey := ml
				if m.HashLabels {
					hashkey, err = m.hashAndEncode(ml)
					if err != nil {
						return nil, err
					}
				}

				// get the match label's rulehashes from calc
				rulehashes := calc.Hashes[hashkey]
				for _, rh := range rulehashes {
					if slices.Contains(comphashes, rh) {
						partialmatched = true
						break
					}
				}
			}

			// A partial with this labelhash successfully
			// matched with comp. Mark it as a success.
			// DO NOT break in case we have only had a blocking
			// match so far but could have a confirmed match.
			if partialmatched {
				matchedInComp = true
				ruledetail[p.Label] = true
				if m.HashLabels {
					ruledetail[labelhash] = true
				}
				if p.IsConstraint {
					// A constraint can only veto its stage. Satisfying one says
					// nothing about whether any of the stage's rules matched, or
					// were even examined.
					constraintdetail[labelhash] = true
					continue
				}
				if p.BlockingAlt {
					blockingMatchedStages[p.Stage] = true
				} else {
					matchedStages[p.Stage] = true
				}
				knownStages[p.Stage] = true
			}
		}

		// none of the partials with this labelhash successfully
		// matched with comp. Mark it as a failure.
		if !matchedInComp {
			// The sender sent hashes for this label, but none matched
			for _, p := range partials {
				knownStages[p.Stage] = true
				ruledetail[p.Label] = false
				if m.HashLabels {
					ruledetail[labelhash] = false
				}
				if p.IsConstraint {
					constraintViolatedStages[p.Stage] = true
					constraintdetail[labelhash] = false
				}
			}
		}
	}

	// 2. Determine which stages matched, failed, or are unknown.
	//
	// Stages() is sorted so that a stage's Requires are resolved before the
	// stage itself. Gate on the resolved status of each requirement, not on
	// its raw rule outcome: a requirement that was only potentially matched,
	// or that was never examined at all (no hash for it in calc, or no hash
	// for it in comp, so section 1 never marked it known), must not be
	// treated as satisfied. An unknown requirement leaves the dependent
	// stage undecided (potential at most), never confirmed.
	const (
		stageUnknown = iota
		stageConfirmedMatched
		stagePotential
		stageConfirmedFailed
	)
	resolved := make(map[string]int)
	confirmedMatchedStages := make(map[string]bool)
	confirmedFailedStages := make(map[string]bool)
	potentialMatchStages := make(map[string]bool)

	for _, stage := range m.MatchingRules.Stages() {
		hasKnownRule := knownStages[stage.Name] // true if a rule matched OR failed
		hasMatchedRule := hasKnownRule && (matchedStages[stage.Name] || blockingMatchedStages[stage.Name])

		allRequiresConfirmed := true
		anyRequiresFailed := false
		for _, reqName := range stage.Requires {
			switch resolved[reqName] {
			case stageConfirmedMatched:
				// requirement satisfied
			case stagePotential:
				allRequiresConfirmed = false
			case stageConfirmedFailed:
				allRequiresConfirmed = false
				anyRequiresFailed = true
			default: // stageUnknown, including a requirement not yet resolved
				// Not examined / not matched: the gate is undecided,
				// not waived.
				allRequiresConfirmed = false
			}
		}

		resolution := stageUnknown
		switch {
		case !hasKnownRule:
			// Never examined against comp. Leave unresolved and
			// record no stagedetail entry.
		case constraintViolatedStages[stage.Name]:
			resolution = stageConfirmedFailed
		case hasMatchedRule && anyRequiresFailed:
			// Own rule matched, but a required stage definitively failed.
			resolution = stageConfirmedFailed
		case hasMatchedRule && allRequiresConfirmed && matchedStages[stage.Name]:
			// A stage fully matches if:
			// 1. At least one of its rules matched (and it wasn't a blocking match)
			// 2. All its required stages are confirmed matched
			resolution = stageConfirmedMatched
		case hasMatchedRule:
			// Blocking-only match, or a required stage is only
			// potential or unknown: undecided, not confirmed.
			resolution = stagePotential
		default: // hasKnownRule && !hasMatchedRule
			// Known and no rule matched.
			resolution = stageConfirmedFailed
		}

		resolved[stage.Name] = resolution
		switch resolution {
		case stageConfirmedMatched:
			confirmedMatchedStages[stage.Name] = true
			stagedetail[stage.Name] = true
		case stagePotential:
			potentialMatchStages[stage.Name] = true
		case stageConfirmedFailed:
			confirmedFailedStages[stage.Name] = true
			stagedetail[stage.Name] = false
		}
	}

	// Final decision:
	matched := false
	potential := len(confirmedFailedStages) == 0 && (len(confirmedMatchedStages) > 0 || len(potentialMatchStages) > 0)

	// A terminal stage can only be confirmed matched when every stage it
	// (transitively) requires was itself confirmed matched; an unexamined
	// or merely potential requirement leaves it potential, not matched.
	for _, stage := range m.MatchingRules.Stages() {
		if m.MatchingRules.IsTerminal(stage.Name) {
			if confirmedMatchedStages[stage.Name] {
				// If any terminal stage matched, we have a confirmed match (and it is no longer just potential)
				matched = true
				potential = false
				break
			}
		}
	}

	return &match.MatchResult{
		Matched:     matched,
		Potential:   potential,
		Rules:       ruledetail,
		Constraints: constraintdetail,
		Stages:      stagedetail,
	}, nil
}
