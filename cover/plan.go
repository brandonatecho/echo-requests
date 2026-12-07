package cover

import (
	"sort"
	"strings"

	"github.com/brandonatecho/echo-requests/echoreq"
)

// Skip is a package that was left out of a request, and why.
type Skip struct {
	Value  string `json:"value"`
	Reason string `json:"reason"`
}

// RequestPlan says which uncovered packages to ask Echo for. Values are in Echo's
// library request form, source/name=version.
type RequestPlan struct {
	ToFile           []string `json:"toFile"`
	AlreadyRequested []string `json:"alreadyRequested"`
	Skipped          []Skip   `json:"skipped"`
}

// RequestKey makes two spellings of one request compare equal. Echo stores library values
// normalized (Go versions get a "v" prefix), so compare case-insensitively and without it, and treat a
// Maven version with and without a ".RELEASE" suffix as the same.
func RequestKey(value string) string {
	v := strings.ToLower(strings.TrimSpace(value))
	if strings.HasPrefix(v, "golang/") {
		v = strings.Replace(v, "=v", "=", 1)
	}
	if strings.HasPrefix(v, "maven/") { // 5.2.9 and 5.2.9.RELEASE are one release (Spring before 5.3)
		v = strings.TrimSuffix(v, ".release")
	}
	return v
}

// PlanRequests turns the packages Echo does not cover into library requests. Packages whose
// lookup failed are skipped, not requested: unknown is not uncovered. Packages without an
// exact version are skipped because Echo marks a versionless library request out of scope.
// existing holds the values already requested (source/name=version) and is used to avoid
// filing duplicates.
func PlanRequests(r *Report, existing []string) *RequestPlan {
	have := make(map[string]bool, len(existing))
	for _, e := range existing {
		have[RequestKey(e)] = true
	}
	p := &RequestPlan{ToFile: []string{}, AlreadyRequested: []string{}, Skipped: []Skip{}}
	seen := map[string]bool{}
	for _, it := range r.Items {
		if it.Covered {
			continue
		}
		val := echoreq.RequestValue(it.Source, it.Name, it.Version)
		switch {
		case it.Error != "":
			p.Skipped = append(p.Skipped, Skip{val, "coverage lookup failed, so it is not known to be uncovered"})
		case strings.TrimSpace(it.Version) == "":
			p.Skipped = append(p.Skipped, Skip{it.Source + "/" + it.Name, "the SBOM has no version for it, and Echo needs an exact version"})
		case seen[RequestKey(val)]:
		case have[RequestKey(val)]:
			seen[RequestKey(val)] = true
			p.AlreadyRequested = append(p.AlreadyRequested, val)
		default:
			seen[RequestKey(val)] = true
			p.ToFile = append(p.ToFile, val)
		}
	}
	sort.Strings(p.ToFile)
	sort.Strings(p.AlreadyRequested)
	return p
}
