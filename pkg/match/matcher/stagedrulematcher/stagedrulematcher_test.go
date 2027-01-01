package stagedrulematcher_test

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/poetic-systems/poem-core/pkg/demographicaltfilter"
	"github.com/poetic-systems/poem-core/pkg/demographicalts"
	"github.com/poetic-systems/poem-core/pkg/demographicalts/dameraulevenshtein"
	dateofbirthalts "github.com/poetic-systems/poem-core/pkg/demographicalts/dateofbirthalts"
	_ "github.com/poetic-systems/poem-core/pkg/demographicalts/diacriticalts"
	"github.com/poetic-systems/poem-core/pkg/demographicalts/metaphone"
	"github.com/poetic-systems/poem-core/pkg/hashing"
	"github.com/poetic-systems/poem-core/pkg/match"
	"github.com/poetic-systems/poem-core/pkg/match/matcher/plaintextmatcher"
	"github.com/poetic-systems/poem-core/pkg/match/matcher/stagedrulematcher"
	"github.com/poetic-systems/poem-core/pkg/match/matchingrules"
	"github.com/poetic-systems/poem-core/pkg/normalization"
	"github.com/poetic-systems/poem-core/pkg/normalization/placeholder"
	"github.com/poetic-systems/poem-core/pkg/normalization/placeholder/institutionaladdress"
	"github.com/poetic-systems/poem-core/pkg/rules"
)

func TestMatch(t *testing.T) {
	var testcases = []struct {
		Name   string
		Raw    map[string]string
		Hashes map[string][]string
	}{
		{
			Name: "diacritic in family name",
			Raw: map[string]string{
				"given":  "Maria",
				"family": "García",
			},
			Hashes: map[string][]string{
				"fullname%given:family":      {"maria|garcía"},
				"fullname%given:family|fold": {"maria|garcia"},
			},
		},
		{
			Name: "diacritic in given and family name",
			Raw: map[string]string{
				"given":  "José",
				"family": "López",
			},
			Hashes: map[string][]string{
				"fullname%given:family":      {"josé|lópez"},
				"fullname%given:family|fold": {"josé|lopez"},
			},
		},
		{
			Name: "no diacritics in names",
			Raw: map[string]string{
				"given":  "Myra",
				"family": "Jones",
			},
			Hashes: map[string][]string{
				"fullname%given:family": {"myra|jones"},
			},
		},
	}

	lower, err := normalization.New("lowercase")
	if err != nil {
		t.Fatalf("Failed to initialize %s normalization", "lowercase")
	}

	diacritics, err := demographicalts.New("diacritics")
	if err != nil {
		t.Fatalf("Failed to initialize %s alternatives function", "diacritics")
	}

	mr, _ := matchingrules.New([]matchingrules.Stage{
		{
			Name: "fullname",
			Rules: rules.RuleSet{
				Normalizations: &normalization.NormalizationSequence{Seq: []normalization.Normalization{lower}},
				Rules: []rules.Rule{
					{Label: "fullname", Components: []rules.RuleDemographic{
						{Label: "given", Keys: []string{"given"}},
						{Label: "family", Keys: []string{"family"}, Alternatives: diacritics},
					}},
				},
			},
			Requires: []string{},
		},
	})

	noop, err := hashing.New("Noop")
	if err != nil {
		t.Fatalf("Unable to instatiate Noop (non-)hashing algorithm: %s", err)
	}

	matcher, err := stagedrulematcher.New(
		mr,
		false,
		noop.HashFunc,
		// empty salt does not matter for noop
		[]byte{},
		plaintextmatcher.PlaintextHashToString,
	)
	if err != nil {
		t.Fatalf("Unable to instatiate rulematcher Matcher: %s", err)
	}

	for _, tc := range testcases {
		t.Run(tc.Name, func(t *testing.T) {
			rawDemographics := &match.Demographics{
				Raw: tc.Raw,
			}

			result, err := match.Match(
				rawDemographics,
				&match.HashedDemographics{
					Hashes:  tc.Hashes,
					Matcher: matcher,
				},
			)
			if err != nil {
				t.Fatalf("Unexpected error determining match status: %s", err)
			}

			if !result.Matched {
				t.Errorf("Expected match status to be true: %v", result)
			}

			for hkey := range tc.Hashes {
				d, ok := result.Rules[hkey]
				if !(ok && d) {
					t.Errorf("Expected match details for %s to be true: %v", hkey, result)
				}
			}
		})
	}
}

// ErrorNormalizer is a no-op normalization function that errors when it
// sees the string "normal" so that we can test what Match() does when
// encountering a normalization error.
type ErrorNormalizer struct{}

func NewErrorNormalizer() (*ErrorNormalizer, error) {
	return &ErrorNormalizer{}, nil
}

var testNormalizationError = errors.New("test normalization error")

func (l *ErrorNormalizer) Apply(input string) (string, error) {
	if strings.Contains(input, "normal") {
		return "", testNormalizationError
	}
	return input, nil
}

// ErrorNoop is a no-op hashing function that errors when it sees the
// string "hash" so that we can test what Match() does when encountering
// a hashing error.
type ErrorNoop struct{}

func NewErrorNoop() (*ErrorNoop, error) {
	return &ErrorNoop{}, nil
}

func (n *ErrorNoop) HashFn(source []byte, salt []byte) ([]byte, error) {
	return n.HashFunc(string(source), salt)
}

var testHashError = errors.New("test hash error")

func (n *ErrorNoop) HashFunc(source string, salt []byte) ([]byte, error) {
	if strings.Contains(source, "hash") {
		return nil, testHashError
	}
	return []byte(source), nil
}

func TestMatchWithErrors(t *testing.T) {
	var testcases = []struct {
		Name   string
		Raw    map[string]string
		Hashes map[string][]string
		Result bool
		Error  error
	}{
		{
			Name: "diacritic in family name, no error",
			Raw: map[string]string{
				"given":  "Maria",
				"family": "García",
				"error":  "",
			},
			Hashes: map[string][]string{
				"fullname%given:family":      {"maria|garcía"},
				"fullname%given:family|fold": {"maria|garcia"},
			},
			Result: true,
			Error:  nil,
		},
		{
			Name: "diacritic in family name, with normailzation error",
			Raw: map[string]string{
				"given":  "José",
				"family": "López",
				"error":  "normalization",
			},
			Hashes: map[string][]string{
				"fullname%given:family":      {"josé|lópez"},
				"fullname%given:family|fold": {"josé|lopez"},
			},
			Result: true,
			Error:  testNormalizationError,
		},
		{
			Name: "no diacritics in names, with hashing error",
			Raw: map[string]string{
				"given":  "Myra",
				"family": "Jones",
				"error":  "hashing",
			},
			Hashes: map[string][]string{
				"fullname%given:family": {"myra|jones"},
			},
			Result: true,
			Error:  testHashError,
		},
		{
			Name: "non-match, no diacritics in names, with hashing error",
			Raw: map[string]string{
				"given":  "Myra",
				"family": "Jones",
				"error":  "hashing",
			},
			Hashes: map[string][]string{
				"fullname%given:family": {"adam|smith"},
			},
			Result: false,
			Error:  testHashError,
		},
	}

	errNoop, err := NewErrorNoop()
	if err != nil {
		t.Fatalf("Unable to instatiate ErrorNoop test (non-)hashing algorithm: %s", err)
	}

	lower, err := normalization.New("lowercase")
	if err != nil {
		t.Fatalf("Failed to initialize %s normalization", "lowercase")
	}

	errnorm, err := NewErrorNormalizer()
	if err != nil {
		t.Fatalf("Failed to initialize test erroring normalization")
	}

	diacritics, err := demographicalts.New("diacritics")
	if err != nil {
		t.Fatalf("Failed to initialize %s alternatives function", "diacritics")
	}

	mr, _ := matchingrules.New([]matchingrules.Stage{
		{
			Name: "fullname",
			Rules: rules.RuleSet{
				Rules: []rules.Rule{
					{Label: "fullname", Components: []rules.RuleDemographic{
						{Label: "given", Keys: []string{"given"}},
						{Label: "family", Keys: []string{"family"}, Alternatives: diacritics},
					}},
				},
			},
			Requires: []string{},
		},
		{
			Name: "other",
			Rules: rules.RuleSet{
				Rules: []rules.Rule{
					{Label: "other", Components: []rules.RuleDemographic{
						{Label: "error", Keys: []string{"error"}},
					}},
				},
			},
			Requires: []string{},
		},
	}, matchingrules.WithNormalizations(&normalization.NormalizationSequence{Seq: []normalization.Normalization{errnorm, lower}}))

	matcher, err := stagedrulematcher.New(
		mr,
		false,
		errNoop.HashFunc,
		// empty salt does not matter for noop
		[]byte{},
		plaintextmatcher.PlaintextHashToString,
	)
	if err != nil {
		t.Fatalf("Unable to instatiate rulematcher Matcher: %s", err)
	}

	for _, tc := range testcases {
		t.Run(tc.Name, func(t *testing.T) {
			rawDemographics := &match.Demographics{
				Raw: tc.Raw,
			}

			result, err := match.Match(
				rawDemographics,
				&match.HashedDemographics{
					Hashes:  tc.Hashes,
					Matcher: matcher,
				},
			)
			if err != nil {
				t.Fatalf("Unexpected returned error from Match() %q", err)
			}

			if !errors.Is(result.HashError, tc.Error) {
				t.Errorf("Expected match result HashError %q to be %q", err, tc.Error)
			}

			if tc.Result != result.Matched {
				t.Errorf("Expected match status to be %t: %v", tc.Result, result)
			}

			if tc.Result {
				for hkey := range tc.Hashes {
					d, ok := result.Rules[hkey]
					if !(ok && d) {
						t.Errorf("Expected match details for %s to be true: %v", hkey, result)
					}
				}
			}
		})
	}
}

// EmptyNormalizer is a normalization function turns any value under an .
type EmptyNormalizer struct{}

func NewEmptyNormalizer() (*EmptyNormalizer, error) {
	return &EmptyNormalizer{}, nil
}

func (l *EmptyNormalizer) Apply(input string) (string, error) {
	return "", nil
}

func TestMatchWithAllValuesNormalizedToBlanks(t *testing.T) {
	var testcases = []struct {
		Name string
		RawA map[string]string
		RawB map[string]string
	}{
		{
			Name: "Maria Garcia",
			RawA: map[string]string{
				"given":  "Maria",
				"family": "García",
				"empty":  "",
			},
			RawB: map[string]string{
				"given":  "maria",
				"family": "garcía",
			},
		},
		{
			Name: "Jose Lopez",
			RawA: map[string]string{
				"given":  "José",
				"family": "López",
				"empty":  "normalization",
			},
			RawB: map[string]string{
				"given":  "josé",
				"family": "lópez",
			},
		},
		{
			Name: "Myra Jones",
			RawA: map[string]string{
				"given":  "Myra",
				"family": "Jones",
				"empty":  "",
			},
			RawB: map[string]string{
				"given":  "myra",
				"family": "jones",
			},
		},
		{
			Name: "Myra Jones != Adam Smith",
			RawA: map[string]string{
				"given":  "Myra",
				"family": "Jones",
				"empty":  "",
			},
			RawB: map[string]string{
				"given":  "adam",
				"family": "smith",
			},
		},
		{
			Name: "Empty",
			RawA: map[string]string{
				"empty": "",
			},
			RawB: map[string]string{},
		},
	}

	emptynorm, err := NewEmptyNormalizer()
	if err != nil {
		t.Fatalf("Failed to initialize test emptying normalization")
	}

	testRules := rules.RuleSet{
		Normalizations: &normalization.NormalizationSequence{Seq: []normalization.Normalization{emptynorm}},
		Rules: []rules.Rule{
			{Label: "fullname", Components: []rules.RuleDemographic{
				{Label: "given", Keys: []string{"given"}},
				{Label: "family", Keys: []string{"family"}},
			}},
			{Label: "other", Components: []rules.RuleDemographic{
				{Label: "empty", Keys: []string{"empty"}},
				{Label: "notreal", Keys: []string{"notreal"}},
			}},
		},
	}

	testStages := []matchingrules.Stage{
		{
			Name:     "fullname",
			Rules:    testRules,
			Requires: []string{},
		},
	}

	testMatchingRules, err := matchingrules.New(testStages)
	if err != nil {
		t.Fatalf("Unable to instatiate test matching rules: %s", err)
	}

	noop, err := hashing.New("Noop")
	if err != nil {
		t.Fatalf("Unable to instatiate Noop (non-)hashing algorithm: %s", err)
	}

	matcher, err := stagedrulematcher.New(
		testMatchingRules,
		false,
		noop.HashFunc,
		// empty salt does not matter for noop
		[]byte{},
		plaintextmatcher.PlaintextHashToString,
	)
	if err != nil {
		t.Fatalf("Unable to instatiate rulematcher Matcher: %s", err)
	}

	for _, tc := range testcases {
		t.Run(tc.Name, func(t *testing.T) {
			rawADemographics := &match.Demographics{
				Raw: tc.RawA,
			}

			hashed, e1, e2 := matcher.HashDemographics(rawADemographics)
			if e1 != nil {
				t.Errorf("Unexpected hash error from matcher.HashDemographics() %q", e1)
			}

			if e2 != nil {
				t.Fatalf("Unexpected fatal error from matcher.HashDemographics() %q", e2)
			}

			result, err := match.Match(
				&match.Demographics{
					Raw: tc.RawB,
				},
				hashed,
			)
			if err != nil {
				t.Fatalf("Unexpected returned error from Match() %q", err)
			}

			// when all values normalize to an empty string it should not be possible to match
			if result.Matched {
				t.Fatalf("Expected match status to be false: %v", result)
			}
		})
	}
}

func TestHashDemographicsCompleteness(t *testing.T) {
	var testcases = []struct {
		Name           string
		Raw            map[string]string
		ExpectedHashes map[string]int // Key -> expected number of hashes
	}{
		{
			Name: "rule with duplicate alternatives producing same hash",
			Raw: map[string]string{
				"given":  "John",
				"family": "Doe",
			},
			ExpectedHashes: map[string]int{
				"fullname%given:family": 1,
			},
		},
		{
			Name: "rule with all components present",
			Raw: map[string]string{
				"given":  "John",
				"family": "Doe",
			},
			ExpectedHashes: map[string]int{
				"fullname%given:family": 1,
			},
		},
		{
			Name: "rule with missing component (family)",
			Raw: map[string]string{
				"given": "John",
			},
			ExpectedHashes: map[string]int{
				"fullname%given:family": 0,
			},
		},
		{
			Name: "rule with empty component value (considered missing)",
			Raw: map[string]string{
				"given":  "John",
				"family": "",
			},
			ExpectedHashes: map[string]int{
				"fullname%given:family": 0,
			},
		},
		{
			Name: "rule with component that has no trustworthy alternatives",
			Raw: map[string]string{
				"given":  "John",
				"family": "NoAlts",
			},
			ExpectedHashes: map[string]int{
				"fullname%given:family": 0,
			},
		},
		{
			Name: "multiple rules, some complete some incomplete",
			Raw: map[string]string{
				"given": "John",
				"city":  "New York",
			},
			ExpectedHashes: map[string]int{
				"fullname%given:family": 0,
				"location%city":         1,
			},
		},
	}

	lower, _ := normalization.New("lowercase")

	// A custom alternatives function that returns empty for "NoAlts" and returns duplicate values otherwise
	testAltsFn := func(v string, key string, limit int) []demographicalts.DemographicAlternative {
		if v == "noalts" {
			return []demographicalts.DemographicAlternative{}
		}

		return []demographicalts.DemographicAlternative{
			{Label: key, Text: v},
			{Label: key, Text: v},
		}
	}

	testRules := rules.RuleSet{
		Normalizations: &normalization.NormalizationSequence{Seq: []normalization.Normalization{lower}},
		Rules: []rules.Rule{
			{Label: "fullname", Components: []rules.RuleDemographic{
				{Label: "given", Keys: []string{"given"}},
				{Label: "family", Keys: []string{"family"}, Alternatives: testAltsFn},
			}},
			{Label: "location", Components: []rules.RuleDemographic{
				{Label: "city", Keys: []string{"city"}, Alternatives: testAltsFn},
			}},
		},
	}

	testStages := []matchingrules.Stage{
		{
			Name:     "fullname",
			Rules:    testRules,
			Requires: []string{},
		},
	}

	testMatchingRules, err := matchingrules.New(testStages)
	if err != nil {
		t.Fatalf("Unable to instatiate test matching rules: %s", err)
	}

	noop, _ := hashing.New("Noop")
	matcher, _ := stagedrulematcher.New(
		testMatchingRules,
		false,
		noop.HashFunc,
		[]byte{},
		plaintextmatcher.PlaintextHashToString,
	)

	for _, tc := range testcases {
		t.Run(tc.Name, func(t *testing.T) {
			raw := &match.Demographics{Raw: tc.Raw}
			hashed, _, err := matcher.HashDemographics(raw)
			if err != nil {
				t.Fatalf("Unexpected fatal error from HashDemographics: %v", err)
			}

			for key, count := range tc.ExpectedHashes {
				actual := len(hashed.Hashes[key])
				if actual != count {
					t.Errorf("For key %s, expected %d hashes, got %d", key, count, actual)
				}
			}
		})
	}
}
func TestMatchPotential(t *testing.T) {
	lower, _ := normalization.New("lowercase")

	mr, _ := matchingrules.New([]matchingrules.Stage{
		{
			Name: "blocking",
			Rules: rules.RuleSet{
				Normalizations: &normalization.NormalizationSequence{Seq: []normalization.Normalization{lower}},
				Rules: []rules.Rule{
					{Label: "city", Components: []rules.RuleDemographic{
						{Label: "city", Keys: []string{"city"}},
					}},
				},
			},
			Requires: []string{},
		},
		{
			Name: "terminal",
			Rules: rules.RuleSet{
				Normalizations: &normalization.NormalizationSequence{Seq: []normalization.Normalization{lower}},
				Rules: []rules.Rule{
					{Label: "fullname", Components: []rules.RuleDemographic{
						{Label: "given", Keys: []string{"given"}},
						{Label: "family", Keys: []string{"family"}},
					}},
				},
			},
			Requires: []string{"blocking"},
		},
	})

	noop, _ := hashing.New("Noop")
	matcher, _ := stagedrulematcher.New(
		mr,
		false,
		noop.HashFunc,
		[]byte{},
		plaintextmatcher.PlaintextHashToString,
	)

	// Case 1: Blocking stage matches, but terminal stage does not match.
	// (Terminal stage's rule doesn't match because 'given' and 'family' are not in comp.Hashes)
	t.Run("blocking matched, terminal not matched", func(t *testing.T) {
		raw := &match.Demographics{
			Raw: map[string]string{
				"city":   "New York",
				"given":  "John",
				"family": "Doe",
			},
		}

		comp := &match.HashedDemographics{
			Hashes: map[string][]string{
				"city%city": {"new york"}, // blocking stage matches
			},
			Matcher: matcher,
		}

		result, err := match.Match(raw, comp)
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}

		if result.Matched {
			t.Errorf("Expected Matched to be false, got true")
		}
		if !result.Potential {
			t.Errorf("Expected Potential to be true, got false\n\t%v\n", result)
		}
	})

	// Case 2: Neither matches.
	t.Run("neither matched", func(t *testing.T) {
		raw := &match.Demographics{
			Raw: map[string]string{
				"city":   "New York",
				"given":  "John",
				"family": "Doe",
			},
		}

		comp := &match.HashedDemographics{
			Hashes: map[string][]string{
				"something-else": {"something-else"},
			},
			Matcher: matcher,
		}

		result, err := match.Match(raw, comp)
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}

		if result.Matched {
			t.Errorf("Expected Matched to be false, got true")
		}
		if result.Potential {
			t.Errorf("Expected Potential to be false, got true")
		}
	})

	// Case 3: Both match.
	t.Run("both matched", func(t *testing.T) {
		raw := &match.Demographics{
			Raw: map[string]string{
				"city":   "New York",
				"given":  "John",
				"family": "Doe",
			},
		}

		comp := &match.HashedDemographics{
			Hashes: map[string][]string{
				"city%city":             {"new york"},
				"fullname%given:family": {"john|doe"},
			},
			Matcher: matcher,
		}

		result, err := match.Match(raw, comp)
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}

		if !result.Matched {
			t.Errorf("Expected Matched to be true, got false")
		}
		if result.Potential {
			t.Errorf("Expected Potential to be false, got true")
		}
	})
}

func TestMatchConstraints(t *testing.T) {
	lower, _ := normalization.New("lowercase")
	noop, _ := hashing.New("Noop")

	mr, _ := matchingrules.New([]matchingrules.Stage{
		{
			Name: "fullname",
			Rules: rules.RuleSet{
				Normalizations: &normalization.NormalizationSequence{Seq: []normalization.Normalization{lower}},
				Rules: []rules.Rule{
					{Label: "fullname", Components: []rules.RuleDemographic{
						{Label: "given", Keys: []string{"given"}},
						{Label: "family", Keys: []string{"family"}},
					}},
				},
				Constraints: []rules.Rule{
					{Label: "fullname_constraint", Components: []rules.RuleDemographic{
						{Label: "suffix", Keys: []string{"suffix"}},
					}},
				},
			},
			Requires: []string{},
		},
	})

	matcher, _ := stagedrulematcher.New(mr, false, noop.HashFunc, []byte{}, plaintextmatcher.PlaintextHashToString)

	t.Run("constraint satisfied (hashes match)", func(t *testing.T) {
		rawA := map[string]string{"given": "Maria", "family": "Garcia", "suffix": "Jr"}
		rawB := map[string]string{"given": "maria", "family": "garcia", "suffix": "jr"}

		hashedA, _, _ := matcher.HashDemographics(&match.Demographics{Raw: rawA})
		hashedB, _, _ := matcher.HashDemographics(&match.Demographics{Raw: rawB})

		result, err := matcher.Match(hashedB, hashedA)
		if err != nil {
			t.Fatalf("Unexpected error: %s", err)
		}
		if !result.Matched {
			t.Errorf("Expected match, got %v", result)
		}
	})

	t.Run("constraint violated (hashes mismatch)", func(t *testing.T) {
		rawA := map[string]string{"given": "Maria", "family": "Garcia", "suffix": "Jr"}
		rawB := map[string]string{"given": "Maria", "family": "Garcia", "suffix": "Sr"}

		hashedA, _, _ := matcher.HashDemographics(&match.Demographics{Raw: rawA})
		hashedB, _, _ := matcher.HashDemographics(&match.Demographics{Raw: rawB})

		result, err := matcher.Match(hashedB, hashedA)
		if err != nil {
			t.Fatalf("Unexpected error: %s", err)
		}
		if result.Matched {
			t.Errorf("Expected no match due to constraint violation, got %v", result)
		}
	})

	t.Run("constraint not triggered (missing from comp)", func(t *testing.T) {
		rawA := map[string]string{"given": "Maria", "family": "Garcia", "suffix": "Jr"}
		rawB := map[string]string{"given": "maria", "family": "garcia"} // 'suffix' missing in B

		hashedA, _, _ := matcher.HashDemographics(&match.Demographics{Raw: rawA})
		hashedB, _, _ := matcher.HashDemographics(&match.Demographics{Raw: rawB})

		result, err := matcher.Match(hashedB, hashedA)
		if err != nil {
			t.Fatalf("Unexpected error: %s", err)
		}
		if !result.Matched {
			t.Errorf("Expected match (constraint should not trigger if missing in comp), got %v", result)
		}
	})

	t.Run("constraint not triggered (missing from calc)", func(t *testing.T) {
		rawA := map[string]string{"given": "Maria", "family": "Garcia"} // 'suffix' missing in A
		rawB := map[string]string{"given": "maria", "family": "garcia", "suffix": "Jr"}

		hashedA, _, _ := matcher.HashDemographics(&match.Demographics{Raw: rawA})
		hashedB, _, _ := matcher.HashDemographics(&match.Demographics{Raw: rawB})

		result, err := matcher.Match(hashedB, hashedA)
		if err != nil {
			t.Fatalf("Unexpected error: %s", err)
		}
		if !result.Matched {
			t.Errorf("Expected match (constraint should not trigger if missing in calc), got %v", result)
		}
	})
}

// An equal constraint must never add to a result: it can veto a stage, but a
// stage is only satisfied, or even examined, through its Rules. (#61)
func TestMatchSatisfiedConstraintIsNeutral(t *testing.T) {
	lower, _ := normalization.New("lowercase")
	noop, _ := hashing.New("Noop")

	rule := func(keys ...string) rules.Rule {
		r := rules.Rule{Label: strings.Join(keys, "-")}
		for _, k := range keys {
			r.Components = append(r.Components, rules.RuleDemographic{Label: k, Keys: []string{k}})
		}
		return r
	}
	ruleset := func(rs, cs []rules.Rule) rules.RuleSet {
		return rules.RuleSet{
			Normalizations: &normalization.NormalizationSequence{Seq: []normalization.Normalization{lower}},
			Rules:          rs,
			Constraints:    cs,
		}
	}
	suffix := func(label string) []rules.Rule {
		return []rules.Rule{{Label: label, Components: rule("suffix").Components}}
	}
	mr, err := matchingrules.New([]matchingrules.Stage{
		{Name: "standalone", Rules: ruleset([]rules.Rule{rule("given", "ssn")}, suffix("standalone_suffix")), Requires: []string{}},
		{Name: "household", Rules: ruleset([]rules.Rule{rule("phone")}, nil), Requires: []string{}},
		{Name: "individual", Rules: ruleset([]rules.Rule{rule("given", "birthDate")}, suffix("individual_suffix")), Requires: []string{"household"}},
	})
	if err != nil {
		t.Fatalf("Unable to instantiate matching rules: %s", err)
	}
	matcher, err := stagedrulematcher.New(mr, false, noop.HashFunc, []byte{}, plaintextmatcher.PlaintextHashToString)
	if err != nil {
		t.Fatalf("Unable to instantiate matcher: %s", err)
	}

	decide := func(t *testing.T, a, b map[string]string, suffixA, suffixB string) *match.MatchResult {
		t.Helper()
		hash := func(raw map[string]string, suffix string) *match.HashedDemographics {
			raw = maps.Clone(raw)
			if suffix != "" {
				raw["suffix"] = suffix
			}
			h, softErr, err := matcher.HashDemographics(&match.Demographics{Raw: raw})
			if err != nil || softErr != nil {
				t.Fatalf("Unexpected hashing error: %v, %v", err, softErr)
			}
			return h
		}
		result, err := matcher.Match(hash(a, suffixA), hash(b, suffixB))
		if err != nil {
			t.Fatalf("Unexpected error: %s", err)
		}
		return result
	}

	testcases := []struct {
		Name               string
		A, B               map[string]string
		Matched, Potential bool
	}{
		{
			Name: "nothing else to compare",
			A:    map[string]string{},
			B:    map[string]string{},
		},
		{
			Name: "every other field differs",
			A:    map[string]string{"given": "Robert", "birthDate": "1950-01-02", "phone": "1", "ssn": "1111"},
			B:    map[string]string{"given": "Walter", "birthDate": "1988-09-10", "phone": "2", "ssn": "2222"},
		},
		{
			Name:      "only the household is known",
			A:         map[string]string{"phone": "1"},
			B:         map[string]string{"phone": "1"},
			Potential: true,
		},
		{
			Name: "same household, different person",
			A:    map[string]string{"given": "Robert", "birthDate": "1950-01-02", "phone": "1"},
			B:    map[string]string{"given": "Walter", "birthDate": "1988-09-10", "phone": "1"},
		},
		{
			Name:    "standalone rule matches",
			A:       map[string]string{"given": "Robert", "ssn": "1111"},
			B:       map[string]string{"given": "Robert", "ssn": "1111"},
			Matched: true,
		},
		{
			Name:    "household and individual match",
			A:       map[string]string{"given": "Robert", "birthDate": "1950-01-02", "phone": "1"},
			B:       map[string]string{"given": "Robert", "birthDate": "1950-01-02", "phone": "1"},
			Matched: true,
		},
	}
	for _, tc := range testcases {
		t.Run(tc.Name, func(t *testing.T) {
			for _, sfx := range []struct{ Name, A, B string }{
				{"no suffix", "", ""},
				{"equal suffix", "Jr", "Jr"},
				{"suffix on one side", "Jr", ""},
			} {
				got := decide(t, tc.A, tc.B, sfx.A, sfx.B)
				if got.Matched != tc.Matched || got.Potential != tc.Potential {
					t.Errorf("%s: got matched=%v potential=%v, want matched=%v potential=%v",
						sfx.Name, got.Matched, got.Potential, tc.Matched, tc.Potential)
				}
			}
			if got := decide(t, tc.A, tc.B, "Jr", "Sr"); got.Matched || got.Potential {
				t.Errorf("differing suffix: got matched=%v potential=%v, want neither", got.Matched, got.Potential)
			}
		})
	}

	t.Run("still reported as satisfied", func(t *testing.T) {
		got := decide(t, map[string]string{}, map[string]string{}, "Jr", "Jr")
		if !got.Constraints["standalone_suffix%suffix"] || !got.Constraints["individual_suffix%suffix"] {
			t.Errorf("Expected both satisfied constraints in Constraints, got %v", got.Constraints)
		}
		if len(got.Stages) != 0 {
			t.Errorf("Expected no stage outcome from a constraint alone, got %v", got.Stages)
		}
	})
}

func TestBlockingAltOnNonFinalComponent(t *testing.T) {
	lower, _ := normalization.New("lowercase")
	noop, _ := hashing.New("Noop")

	mr, _ := matchingrules.New([]matchingrules.Stage{
		{
			Name: "fullname",
			Rules: rules.RuleSet{
				Normalizations: &normalization.NormalizationSequence{Seq: []normalization.Normalization{lower}},
				Rules: []rules.Rule{
					{
						Label: "fullname",
						Components: []rules.RuleDemographic{
							// Metaphone returns a blocking alt (Score: math.MaxInt16)
							{Label: "given", Keys: []string{"given"}, Alternatives: metaphone.Metaphone},
							{Label: "family", Keys: []string{"family"}, Alternatives: demographicalts.IdentityDemographicAlternativesFn},
						},
					},
				},
			},
			Requires: []string{},
		},
	})

	matcher, _ := stagedrulematcher.New(mr, false, noop.HashFunc, []byte{}, plaintextmatcher.PlaintextHashToString)

	// Jon and John should have the same metaphone.
	// Calc has Jon (identity) and Jon|metaphone (blocking)
	// Comp has John (identity)
	// If they match on metaphone, the match is a blocking match.
	// Because the rule has two components, the rule match itself should be "potential" if it's only a blocking match.

	// We need to make sure the hashes are generated correctly.
	// HashDemographics will produce hashes for:
	// fullname%given:family (if both match)
	// fullname%given|metaphone:family (if metaphone matches)

	// Let's use the actual names from the prompt.
	// Calc has Jon Smith, comp has John Smith.
	// fullname%given|metaphone:family should be in hashes if metaphone matches.

	rawCalc := map[string]string{
		"given":  "Jon",
		"family": "Smith",
	}
	rawComp := map[string]string{
		"given":  "John",
		"family": "Smith",
	}

	hashedCalc, _, _ := matcher.HashDemographics(&match.Demographics{Raw: rawCalc})
	hashedComp, _, _ := matcher.HashDemographics(&match.Demographics{Raw: rawComp})

	result, err := matcher.Match(hashedCalc, hashedComp)
	if err != nil {
		t.Fatalf("Unexpected error determining match status: %s", err)
	}

	// If the bug exists, result.Matched will be true.
	// If the bug is fixed, result.Matched should be false, and result.Potential should be true.
	if result.Matched {
		t.Errorf("Bug 1: Expected Matched=false (because it's a blocking match), but got Matched=true")
	}
	if !result.Potential {
		t.Errorf("Bug 1: Expected Potential=true, but got Potential=false")
	}
}

func TestBlockingPrerequisitePotentialDependentStage(t *testing.T) {
	lower, _ := normalization.New("lowercase")
	noop, _ := hashing.New("Noop")

	mr, _ := matchingrules.New([]matchingrules.Stage{
		{
			Name: "stage1",
			Rules: rules.RuleSet{
				Normalizations: &normalization.NormalizationSequence{Seq: []normalization.Normalization{lower}},
				Rules: []rules.Rule{
					{
						Label: "rule1",
						Components: []rules.RuleDemographic{
							{Label: "given", Keys: []string{"given"}, Alternatives: metaphone.Metaphone},
						},
					},
				},
			},
			Requires: []string{},
		},
		{
			Name: "stage2",
			Rules: rules.RuleSet{
				Normalizations: &normalization.NormalizationSequence{Seq: []normalization.Normalization{lower}},
				Rules: []rules.Rule{
					{
						Label: "rule2",
						Components: []rules.RuleDemographic{
							{Label: "family", Keys: []string{"family"}, Alternatives: demographicalts.IdentityDemographicAlternativesFn},
						},
					},
				},
			},
			Requires: []string{"stage1"},
		},
	})

	matcher, _ := stagedrulematcher.New(mr, false, noop.HashFunc, []byte{}, plaintextmatcher.PlaintextHashToString)

	// Calc has Jon (which will match via metaphone, a blocking alt) and Smith.
	// Comp has John (which will match via identity) and Smith.
	// Because Jon and John have the same metaphone, they match.
	// But since metaphone is a blocking alt, stage1 will be a potential match.
	// Stage2 requires stage1. Stage2 matches family=Smith.
	// Therefore stage2 should also be a potential match, not a failure.

	rawCalc := map[string]string{
		"given":  "Jon",
		"family": "Smith",
	}
	rawComp := map[string]string{
		"given":  "John",
		"family": "Smith",
	}

	hashedCalc, _, _ := matcher.HashDemographics(&match.Demographics{Raw: rawCalc})
	hashedComp, _, _ := matcher.HashDemographics(&match.Demographics{Raw: rawComp})

	result, err := matcher.Match(hashedComp, hashedCalc)
	if err != nil {
		t.Fatalf("Unexpected error: %s", err)
	}

	// If the bug exists, stage2 will be in confirmedFailedStages, and result.Matched will be false, result.Potential will be false.
	// If the bug is fixed, stage2 should be a potential match, and result.Potential should be true.

	if result.Matched {
		t.Errorf("Expected Matched=false, got Matched=%t", result.Matched)
	}
	if !result.Potential {
		t.Errorf("Expected Potential=true, got Potential=%t", result.Potential)
	}
}

func TestMatchResultCollections(t *testing.T) {
	lower, _ := normalization.New("lowercase")
	noop, _ := hashing.New("Noop")

	mr, _ := matchingrules.New([]matchingrules.Stage{
		{
			Name: "stage1",
			Rules: rules.RuleSet{
				Normalizations: &normalization.NormalizationSequence{Seq: []normalization.Normalization{lower}},
				Rules: []rules.Rule{
					{
						Label: "rule1",
						Components: []rules.RuleDemographic{
							{Label: "given", Keys: []string{"given"}},
						},
					},
				},
				Constraints: []rules.Rule{
					{
						Label: "rule_constraint",
						Components: []rules.RuleDemographic{
							{Label: "suffix", Keys: []string{"suffix"}},
						},
					},
				},
			},
			Requires: []string{},
		},
		{
			Name: "stage2",
			Rules: rules.RuleSet{
				Normalizations: &normalization.NormalizationSequence{Seq: []normalization.Normalization{lower}},
				Rules: []rules.Rule{
					{
						Label: "rule2",
						Components: []rules.RuleDemographic{
							{Label: "family", Keys: []string{"family"}},
						},
					},
				},
			},
			Requires: []string{"stage1"},
		},
	})

	matcher, _ := stagedrulematcher.New(mr, false, noop.HashFunc, []byte{}, plaintextmatcher.PlaintextHashToString)

	t.Run("all collections populated correctly on match", func(t *testing.T) {
		rawA := map[string]string{
			"given":  "John",
			"family": "Doe",
			"suffix": "Jr",
		}
		rawB := map[string]string{
			"given":  "john",
			"family": "doe",
			"suffix": "jr",
		}

		hashedA, _, _ := matcher.HashDemographics(&match.Demographics{Raw: rawA})
		hashedB, _, _ := matcher.HashDemographics(&match.Demographics{Raw: rawB})

		result, err := matcher.Match(hashedB, hashedA)
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}

		// Check Rules
		if !result.Rules["rule1%given"] {
			t.Errorf("Expected rule1%%given to be matched in Rules collection")
		}
		if !result.Rules["rule2%family"] {
			t.Errorf("Expected rule2%%family to be matched in Rules collection")
		}

		// Check Constraints
		if !result.Constraints["rule_constraint%suffix"] {
			t.Errorf("Expected constraint rule_constraint%%suffix to be satisfied in Constraints collection")
		}

		// Check Stages
		if !result.Stages["stage1"] {
			t.Errorf("Expected stage1 to be matched in Stages collection")
		}
		if !result.Stages["stage2"] {
			t.Errorf("Expected stage2 to be matched in Stages collection")
		}
	})

	t.Run("collections reflect failures and violations", func(t *testing.T) {
		rawA := map[string]string{
			"given":  "John",
			"family": "Doe",
			"suffix": "Jr",
		}
		// Violate constraint: suffix mismatch
		// Rule2 fails because family is missing or different
		rawB := map[string]string{
			"given":  "john",
			"family": "Smith", // Violates rule2
			"suffix": "Sr",    // Violates constraint
		}

		hashedA, _, _ := matcher.HashDemographics(&match.Demographics{Raw: rawA})
		hashedB, _, _ := matcher.HashDemographics(&match.Demographics{Raw: rawB})

		result, err := matcher.Match(hashedB, hashedA)
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}

		// rule1 matched
		if !result.Rules["rule1%given"] {
			t.Errorf("Expected rule1%%given to be matched")
		}
		// rule2 (family) did not match
		if result.Rules["rule2%family"] {
			t.Errorf("Expected rule2%%family to be NOT matched")
		}

		// constraint (suffix) violated
		if result.Constraints["rule_constraint%suffix"] {
			t.Errorf("Expected constraint rule_constraint%%suffix to be NOT satisfied")
		}

		// stage1 failed because constraint was violated
		if result.Stages["stage1"] {
			t.Errorf("Expected stage1 to be NOT matched due to constraint violation")
		}
		// stage2 failed because stage1 did not match
		if result.Stages["stage2"] {
			t.Errorf("Expected stage2 to be NOT matched because stage1 failed")
		}
	})
}

func TestCrossMatch(t *testing.T) {
	lower, _ := normalization.New("lowercase")
	noop, _ := hashing.New("Noop")

	// We want to see if Identity.FirstName can match by reading from raw Demographics keys.

	mr, _ := matchingrules.New([]matchingrules.Stage{
		{
			Name: "stage1",
			Rules: rules.RuleSet{
				Normalizations: &normalization.NormalizationSequence{Seq: []normalization.Normalization{lower}},
				Rules: []rules.Rule{
					{
						Label: "Identity",
						Components: []rules.RuleDemographic{
							{Label: "FirstName", Keys: []string{"first_name", "given", "nickname"}},
						},
					},
				},
			},
			Requires: []string{},
		},
	})

	matcher, _ := stagedrulematcher.New(
		mr,
		false,
		noop.HashFunc,
		[]byte{},
		plaintextmatcher.PlaintextHashToString,
	)

	// The calcualted hash reads the value from first_name
	rawCalc := &match.Demographics{
		Raw: map[string]string{
			"first_name": "John",
		},
	}
	hashedCalc, _, _ := matcher.HashDemographics(rawCalc)

	// our first test has a different value for first_name, but has a matching value in nickname
	rawComp := &match.Demographics{
		Raw: map[string]string{
			"first_name": "Johnathan",
			"nickname":   "John",
		},
	}
	hashedComp, _, _ := matcher.HashDemographics(rawComp)

	result, err := matcher.Match(hashedCalc, hashedComp)

	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	if !result.Matched {
		t.Errorf("Expected match for Identity.FirstName between first_name and nickname, but got Matched=false. Rules: %v", result.Rules)
	}

	// our second test doesn't have first_name at all, but it does have given, which should match
	rawComp2 := &match.Demographics{
		Raw: map[string]string{
			"given": "John",
		},
	}
	hashedComp2, _, _ := matcher.HashDemographics(rawComp2)

	result2, err := matcher.Match(hashedCalc, hashedComp2)

	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	if !result2.Matched {
		t.Errorf("Expected match for Identity.FirstName between first_name and given, but got Matched=false. Rules: %v", result2.Rules)
	}
}

func TestMatchWithMatchLabels(t *testing.T) {
	lower, _ := normalization.New("lowercase")
	noop, _ := hashing.New("Noop")

	mr, _ := matchingrules.New([]matchingrules.Stage{
		{
			Name: "dob_stage",
			Rules: rules.RuleSet{
				Normalizations: &normalization.NormalizationSequence{Seq: []normalization.Normalization{lower}},
				Rules: []rules.Rule{
					{
						Label: "dob_rule",
						Components: []rules.RuleDemographic{
							{Label: "dob", Keys: []string{"dob"}, Alternatives: dateofbirthalts.PlusOrMinus1Day},
						},
					},
				},
			},
			Requires: []string{},
		},
		{
			Name: "levenshtein_stage",
			Rules: rules.RuleSet{
				Normalizations: &normalization.NormalizationSequence{Seq: []normalization.Normalization{lower}},
				Rules: []rules.Rule{
					{
						Label: "lev_rule",
						Components: []rules.RuleDemographic{
							{Label: "name", Keys: []string{"name"}, Alternatives: dameraulevenshtein.Distance1(5)},
						},
					},
				},
			},
			Requires: []string{},
		},
	})

	matcher, _ := stagedrulematcher.New(mr, false, noop.HashFunc, []byte{}, plaintextmatcher.PlaintextHashToString)

	t.Run("DOB +/- 1 day match", func(t *testing.T) {
		// calc = 1980-05-10
		// comp = 1980-05-11
		rawCalc := &match.Demographics{Raw: map[string]string{"dob": "1980-05-10"}}
		rawComp := &match.Demographics{Raw: map[string]string{"dob": "1980-05-11"}}

		hashedCalc, _, _ := matcher.HashDemographics(rawCalc)
		hashedComp, _, _ := matcher.HashDemographics(rawComp)

		result, err := matcher.Match(hashedCalc, hashedComp)
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}

		if !result.Matched {
			t.Errorf("Expected DOB +/- 1 day to match, but got Matched=%t. Result: %+v", result.Matched, result)
		}
	})

	t.Run("Levenshtein distance 2 should NOT match", func(t *testing.T) {
		// johnson vs jahnsen (distance 2: o->a, n->n, s->s, o->e, n->n... wait)
		// j o h n s o n
		// j a h n s e n
		// edits: o->a, o->e. Total 2.
		rawCalc := &match.Demographics{Raw: map[string]string{"name": "johnson"}}
		rawComp := &match.Demographics{Raw: map[string]string{"name": "jahnsen"}}

		hashedCalc, _, _ := matcher.HashDemographics(rawCalc)
		hashedComp, _, _ := matcher.HashDemographics(rawComp)

		result, err := matcher.Match(hashedCalc, hashedComp)
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}

		if result.Matched {
			t.Errorf("Expected Levenshtein distance 2 NOT to match, but got Matched=%t. Result: %+v", result.Matched, result)
		}
	})
}

func TestMatchWithDemographicAltFilter(t *testing.T) {
	lower, _ := normalization.New("lowercase")
	noop, _ := hashing.New("Noop")

	customAlts := func(v string, key string, limit int) []demographicalts.DemographicAlternative {
		if v == "john" {
			return []demographicalts.DemographicAlternative{
				{Label: key, Text: "john_fuzzy", Score: 5},
			}
		}
		return []demographicalts.DemographicAlternative{
			{Label: key, Text: v, Score: 0},
		}
	}

	mr, _ := matchingrules.New([]matchingrules.Stage{
		{
			Name: "stage1",
			Rules: rules.RuleSet{
				Normalizations: &normalization.NormalizationSequence{Seq: []normalization.Normalization{lower}},
				Rules: []rules.Rule{
					{
						Label: "rule1",
						Components: []rules.RuleDemographic{
							{Label: "given", Keys: []string{"given"}, Alternatives: customAlts},
						},
						Filter: demographicaltfilter.MaxFuzzy(0),
					},
				},
			},
			Requires: []string{},
		},
	})

	matcher, _ := stagedrulematcher.New(mr, false, noop.HashFunc, []byte{}, plaintextmatcher.PlaintextHashToString)

	t.Run("filter excludes fuzzy match", func(t *testing.T) {
		// Calc has 'john' which produces 'john_fuzzy' (score 5)
		// Comp has 'john_fuzzy' which produces 'john_fuzzy' (score 0)
		// MaxFuzzy(0) should exclude this match.

		raw := &match.Demographics{Raw: map[string]string{"given": "john"}}
		hashed, _, _ := matcher.HashDemographics(raw)

		rawComp := &match.Demographics{Raw: map[string]string{"given": "john_fuzzy"}}
		hashedComp, _, _ := matcher.HashDemographics(rawComp)

		result, err := matcher.Match(hashed, hashedComp)
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}

		if result.Matched {
			t.Errorf("Expected Matched=false due to filter, but got Matched=%t\n calc: %#v\n comp: %#v", result.Matched, hashed.Hashes, hashedComp.Hashes)
		}
	})

	t.Run("filter allows exact match", func(t *testing.T) {
		// Calc has 'jane' which produces 'jane' (score 0)
		// Comp has 'jane' which produces 'jane' (score 0)
		// MaxFuzzy(0) should allow this match.

		raw := &match.Demographics{Raw: map[string]string{"given": "jane"}}
		hashed, _, _ := matcher.HashDemographics(raw)

		rawComp := &match.Demographics{Raw: map[string]string{"given": "jane"}}
		hashedComp, _, _ := matcher.HashDemographics(rawComp)

		result, err := matcher.Match(hashed, hashedComp)
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}

		if !result.Matched {
			t.Errorf("Expected Matched=true, but got Matched=%t", result.Matched)
		}
	})
}

func TestHashDemographicsWithDemographicAltFilter(t *testing.T) {
	lower, _ := normalization.New("lowercase")
	noop, _ := hashing.New("Noop")

	customAlts := func(v string, key string, limit int) []demographicalts.DemographicAlternative {
		return []demographicalts.DemographicAlternative{
			{Label: key, Text: v, Score: 0},
			{Label: key, Text: v + "_fuzzy", Score: 5},
		}
	}

	filteredmr, _ := matchingrules.New([]matchingrules.Stage{
		{
			Name: "stage1",
			Rules: rules.RuleSet{
				Normalizations: &normalization.NormalizationSequence{Seq: []normalization.Normalization{lower}},
				Rules: []rules.Rule{
					{
						Label: "rule1",
						Components: []rules.RuleDemographic{
							{Label: "given", Keys: []string{"given"}, Alternatives: customAlts},
						},
						Filter: demographicaltfilter.MaxFuzzy(0),
					},
				},
			},
			Requires: []string{},
		},
	})

	filteredmatcher, _ := stagedrulematcher.New(filteredmr, false, noop.HashFunc, []byte{}, plaintextmatcher.PlaintextHashToString)

	unfilteredmr, _ := matchingrules.New([]matchingrules.Stage{
		{
			Name: "stage1",
			Rules: rules.RuleSet{
				Normalizations: &normalization.NormalizationSequence{Seq: []normalization.Normalization{lower}},
				Rules: []rules.Rule{
					{
						Label: "rule1",
						Components: []rules.RuleDemographic{
							{Label: "given", Keys: []string{"given"}, Alternatives: customAlts},
						},
					},
				},
			},
			Requires: []string{},
		},
	})

	unfilteredmatcher, _ := stagedrulematcher.New(unfilteredmr, false, noop.HashFunc, []byte{}, plaintextmatcher.PlaintextHashToString)

	t.Run("filter excludes fuzzy alternative", func(t *testing.T) {
		// The unfiltered hashes have both 'john' (score 0) and 'john_fuzzy' (score 5)
		// The filtered hashes have only 'john' (score 0)

		raw := &match.Demographics{
			Raw: map[string]string{"given": "john"},
		}

		unfilteredhashed, _, _ := unfilteredmatcher.HashDemographics(raw)
		unfiltered := unfilteredhashed.Hashes["rule1%given"]

		filteredhashed, _, _ := filteredmatcher.HashDemographics(raw)
		filtered := filteredhashed.Hashes["rule1%given"]

		if !(slices.Contains(unfiltered, "john") && slices.Contains(unfiltered, "john_fuzzy")) {
			t.Errorf("unfiltered hashes do not contain expected values: %#v", unfiltered)
		}

		if !slices.Contains(filtered, "john") {
			t.Errorf("filtered hashes does not contain expected value: %#v", filtered)
		}

		if slices.Contains(filtered, "john_fuzzy") {
			t.Errorf("filtered hashes contains unexpected value that should be filtered: %#v", filtered)
		}
	})
}

// A required stage that is unknown — because neither, or only one of the
// two sides supplied hashes for it, so section 1 of Match never marked it
// known — must not vacuously satisfy Requires. The dependent stage is
// potential, not confirmed, and a terminal dependent must not match.
func TestMatchRequiresUnknownBlocksConfirmation(t *testing.T) {
	lower, _ := normalization.New("lowercase")
	noop, _ := hashing.New("Noop")

	mr, err := matchingrules.New([]matchingrules.Stage{
		{
			Name: "household",
			Rules: rules.RuleSet{
				Normalizations: &normalization.NormalizationSequence{Seq: []normalization.Normalization{lower}},
				Rules: []rules.Rule{
					{Label: "household_rule", Components: []rules.RuleDemographic{
						{Label: "household", Keys: []string{"household"}},
					}},
				},
			},
			Requires: []string{},
		},
		{
			Name: "individual",
			Rules: rules.RuleSet{
				Normalizations: &normalization.NormalizationSequence{Seq: []normalization.Normalization{lower}},
				Rules: []rules.Rule{
					{Label: "individual_rule", Components: []rules.RuleDemographic{
						{Label: "given", Keys: []string{"given"}},
						{Label: "birthDate", Keys: []string{"birthDate"}},
					}},
				},
			},
			Requires: []string{"household"},
		},
	})
	if err != nil {
		t.Fatalf("Unable to instantiate matching rules: %s", err)
	}

	matcher, _ := stagedrulematcher.New(mr, false, noop.HashFunc, []byte{}, plaintextmatcher.PlaintextHashToString)

	individual := map[string]string{"given": "John", "birthDate": "1980-01-01"}
	withHousehold := func(h string) map[string]string {
		raw := map[string]string{}
		for k, v := range individual {
			raw[k] = v
		}
		raw["household"] = h
		return raw
	}

	testcases := []struct {
		Name       string
		Calc, Comp map[string]string
		Matched    bool
		Potential  bool
		Individual *bool // expected Stages["individual"], nil if entry must be absent
		Household  *bool
	}{
		{
			Name:      "household absent on both sides",
			Calc:      individual,
			Comp:      individual,
			Potential: true,
		},
		{
			Name:      "household present only in comp",
			Calc:      individual,
			Comp:      withHousehold("H1"),
			Potential: true,
		},
		{
			Name:      "household present only in calc",
			Calc:      withHousehold("H1"),
			Comp:      individual,
			Potential: true,
		},
		{
			Name:       "household examined and mismatched",
			Calc:       withHousehold("H1"),
			Comp:       withHousehold("H2"),
			Household:  ptr(false),
			Individual: ptr(false),
		},
		{
			Name:       "household and individual matched",
			Calc:       withHousehold("H1"),
			Comp:       withHousehold("H1"),
			Matched:    true,
			Household:  ptr(true),
			Individual: ptr(true),
		},
	}

	for _, tc := range testcases {
		t.Run(tc.Name, func(t *testing.T) {
			hashedCalc, _, err := matcher.HashDemographics(&match.Demographics{Raw: tc.Calc})
			if err != nil {
				t.Fatalf("HashDemographics(calc): %v", err)
			}
			hashedComp, _, err := matcher.HashDemographics(&match.Demographics{Raw: tc.Comp})
			if err != nil {
				t.Fatalf("HashDemographics(comp): %v", err)
			}

			result, err := matcher.Match(hashedCalc, hashedComp)
			if err != nil {
				t.Fatalf("Unexpected error: %v", err)
			}
			if result.Matched != tc.Matched {
				t.Errorf("Matched = %v, want %v: %v", result.Matched, tc.Matched, result)
			}
			if result.Potential != tc.Potential {
				t.Errorf("Potential = %v, want %v: %v", result.Potential, tc.Potential, result)
			}
			checkStage(t, "individual", result.Stages, tc.Individual)
			checkStage(t, "household", result.Stages, tc.Household)
		})
	}
}

func ptr(b bool) *bool { return &b }

func checkStage(t *testing.T, name string, stages map[string]bool, want *bool) {
	t.Helper()
	got, ok := stages[name]
	if want == nil {
		if ok {
			t.Errorf("Stages[%q] = %v, want absent: %v", name, got, stages)
		}
		return
	}
	if !ok || got != *want {
		t.Errorf("Stages[%q] = %v (present=%v), want %v: %v", name, got, ok, *want, stages)
	}
}

// The Requires gate must propagate transitively: if base is unknown, a
// dependent middle stage is only potential, so the terminal stage that
// requires middle must not be confirmed either.
func TestMatchRequiresUnknownPropagatesTransitively(t *testing.T) {
	lower, _ := normalization.New("lowercase")
	noop, _ := hashing.New("Noop")

	single := func(label, key string) rules.RuleSet {
		return rules.RuleSet{
			Normalizations: &normalization.NormalizationSequence{Seq: []normalization.Normalization{lower}},
			Rules: []rules.Rule{
				{Label: label, Components: []rules.RuleDemographic{
					{Label: key, Keys: []string{key}},
				}},
			},
		}
	}

	mr, err := matchingrules.New([]matchingrules.Stage{
		{Name: "base", Rules: single("base_rule", "given"), Requires: []string{}},
		{Name: "middle", Rules: single("middle_rule", "family"), Requires: []string{"base"}},
		{Name: "terminal", Rules: single("terminal_rule", "birthDate"), Requires: []string{"middle"}},
	})
	if err != nil {
		t.Fatalf("Unable to instantiate matching rules: %s", err)
	}

	matcher, _ := stagedrulematcher.New(mr, false, noop.HashFunc, []byte{}, plaintextmatcher.PlaintextHashToString)

	hashedCalc, _, _ := matcher.HashDemographics(&match.Demographics{Raw: map[string]string{
		"given": "John", "family": "Doe", "birthDate": "1980-01-01",
	}})
	// comp supplies family and birthDate but no given: base is unknown.
	hashedComp, _, _ := matcher.HashDemographics(&match.Demographics{Raw: map[string]string{
		"family": "Doe", "birthDate": "1980-01-01",
	}})

	result, err := matcher.Match(hashedCalc, hashedComp)
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	if result.Matched {
		t.Errorf("Expected Matched=false with base unexamined, got %v", result)
	}
	if !result.Potential {
		t.Errorf("Expected Potential=true, got %v", result)
	}
	if v, ok := result.Stages["terminal"]; ok && v {
		t.Errorf("Expected terminal not confirmed, got Stages: %v", result.Stages)
	}
	if v, ok := result.Stages["middle"]; ok && v {
		t.Errorf("Expected middle not confirmed, got Stages: %v", result.Stages)
	}
}

func TestPrefixKeys(t *testing.T) {
	mr, err := matchingrules.New([]matchingrules.Stage{{
		Name: "phone",
		Rules: rules.RuleSet{
			Rules: []rules.Rule{
				{Label: "phone", Components: []rules.RuleDemographic{
					{Label: "phone", Keys: []string{"phone*"}},
				}},
			},
		},
		Requires: []string{},
	}})
	if err != nil {
		t.Fatalf("matchingrules.New: %s", err)
	}
	noop, err := hashing.New("Noop")
	if err != nil {
		t.Fatalf("Noop hashing: %s", err)
	}
	m, err := stagedrulematcher.New(mr, false, noop.HashFunc, []byte{}, plaintextmatcher.PlaintextHashToString)
	if err != nil {
		t.Fatalf("stagedrulematcher.New: %s", err)
	}

	hash := func(raw map[string]string) *match.HashedDemographics {
		hd, herr, err := m.HashDemographics(&match.Demographics{Raw: raw})
		if err != nil || herr != nil {
			t.Fatalf("HashDemographics: %v %v", err, herr)
		}
		return hd
	}
	// The second phone of one side is the twelfth key of the other; no key list names either. phoneType is not in the family.
	a := hash(map[string]string{"phone": "111", "phone.2": "222"})
	b := &match.Demographics{Raw: map[string]string{"phone.12": "222", "phoneType": "mobile"}}
	got, err := match.Match(b, &match.HashedDemographics{Hashes: a.Hashes, Matcher: m})
	if err != nil {
		t.Fatalf("Match: %s", err)
	}
	if !got.Matched {
		t.Errorf("expected a numbered family to match across numbered keys: %v", got)
	}
	// A family reads "phone" and "phone.N" only, never other keys.
	none := &match.Demographics{Raw: map[string]string{"fax": "222"}}
	got, err = match.Match(none, &match.HashedDemographics{Hashes: a.Hashes, Matcher: m})
	if err != nil {
		t.Fatalf("Match: %s", err)
	}
	if got.Matched {
		t.Errorf("unrelated key must not match: %v", got)
	}
}

// TestNumberedAddressReadsOwnParts checks that a numbered street line ("line.1") is read with its own
// city, region and postal code ("city.1", "region.1", "postal.1"), never with the first address's.
func TestNumberedAddressReadsOwnParts(t *testing.T) {
	institutional := placeholder.New("institutionaladdress", []placeholder.PlaceholderCheck{
		&institutionaladdress.Check{
			CityKey:  normalization.AddressCityKey,
			StateKey: normalization.AddressRegionKey,
			ZipKey:   normalization.AddressPostalKey,
		},
	})
	mr, err := matchingrules.New([]matchingrules.Stage{{
		Name: "address",
		Rules: rules.RuleSet{
			Rules: []rules.Rule{
				{Label: "address", Components: []rules.RuleDemographic{
					{Label: "given", Keys: []string{"given"}},
					{Label: "line", Keys: []string{"line*"},
						Normalizations: &normalization.NormalizationSequence{Seq: []normalization.Normalization{institutional}}},
				}},
			},
		},
		Requires: []string{},
	}})
	if err != nil {
		t.Fatalf("matchingrules.New: %s", err)
	}
	noop, err := hashing.New("Noop")
	if err != nil {
		t.Fatalf("Noop hashing: %s", err)
	}
	m, err := stagedrulematcher.New(mr, false, noop.HashFunc, []byte{}, plaintextmatcher.PlaintextHashToString)
	if err != nil {
		t.Fatalf("stagedrulematcher.New: %s", err)
	}

	// The institutional address is the README example of github.com/poetic-systems/institutionaladdress.
	const jail = "GLEN RAY RD. BOX A"
	left := map[string]string{"given": "Amara", "line": "12 Oak St", "city": "Springfield", "region": "IL", "postal": "62701"}
	right := map[string]string{"given": "Amara", "line": "9 Elm Ave", "city": "Dayton", "region": "OH", "postal": "45402"}
	jailFirst := map[string]string{"given": "Amara", "line": jail, "city": "ALDERSON", "region": "WV", "postal": "24910"}
	withJail := func(base map[string]string) map[string]string {
		r := maps.Clone(base)
		r["line.1"], r["city.1"], r["region.1"], r["postal.1"] = jail, "ALDERSON", "WV", "24910"
		return r
	}
	// A second address with no city of its own: it must not borrow the first address's.
	jailNoCity := func(base map[string]string) map[string]string {
		r := maps.Clone(base)
		r["city"], r["region"], r["postal"] = "ALDERSON", "WV", "24910"
		r["line.1"] = jail
		return r
	}
	for _, tc := range []struct {
		name        string
		left, right map[string]string
		want        bool
	}{
		{"institutional address first is a placeholder", jailFirst, jailFirst, false},
		{"institutional address second is a placeholder", withJail(left), withJail(right), false},
		{"second address without its own city is kept", jailNoCity(left), jailNoCity(right), true},
		{"ordinary second address still matches", with(left, "line.1", "5 Pine Rd"), with(right, "line.1", "5 Pine Rd"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hd, herr, err := m.HashDemographics(&match.Demographics{Raw: tc.left})
			if err != nil || herr != nil {
				t.Fatalf("HashDemographics: %v %v", err, herr)
			}
			got, err := match.Match(&match.Demographics{Raw: tc.right}, &match.HashedDemographics{Hashes: hd.Hashes, Matcher: m})
			if err != nil {
				t.Fatalf("Match: %s", err)
			}
			if got.Matched != tc.want {
				t.Errorf("Matched = %t, want %t", got.Matched, tc.want)
			}
		})
	}
}

func with(base map[string]string, kv ...string) map[string]string {
	r := maps.Clone(base)
	for i := 0; i+1 < len(kv); i += 2 {
		r[kv[i]] = kv[i+1]
	}
	return r
}
