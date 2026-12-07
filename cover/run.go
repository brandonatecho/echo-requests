package cover

import (
	"context"
	"errors"
	"fmt"

	"github.com/brandonatecho/echo-requests/echoreq"
)

// Service is the part of the Echo API Run needs. *echoreq.Client implements it.
type Service interface {
	Package(ctx context.Context, source, name string) (*echoreq.Package, error)
	ListRequests(ctx context.Context) ([]echoreq.RequestItem, error)
	CreateLibraryRequest(ctx context.Context, values []string) (int, error)
}

// Filer is the part of the Echo API File needs.
type Filer interface {
	CreateLibraryRequest(ctx context.Context, values []string) (int, error)
}

var _ Service = (*echoreq.Client)(nil)

// Outcome is the result of asking Echo for the packages it does not cover.
type Outcome struct {
	Submitted  bool         `json:"submitted"` // false: a dry run, nothing was filed
	Coverage   *Report      `json:"coverage"`
	Plan       *RequestPlan `json:"plan"`
	Filed      []string     `json:"filed"`      // values Echo accepted
	RequestIDs []int        `json:"requestIds"` // one per call to Echo
	Refused    []Skip       `json:"refused"`    // values Echo's format check rejected
}

// RunPurls is Run for the package URLs of an SBOM.
func RunPurls(ctx context.Context, svc Service, purls []string, submit bool) (*Outcome, error) {
	rep, err := AnalyzePurls(ctx, purls, svc.Package, 8)
	if err != nil {
		return nil, err
	}
	return run(ctx, svc, rep, submit)
}

// Run checks refs against the Echo catalog and asks Echo to add the library versions it does
// not cover, leaving out anything already requested. Without submit it only reports what it
// would file.
func Run(ctx context.Context, svc Service, refs []Ref, submit bool) (*Outcome, error) {
	rep, err := AnalyzeRefs(ctx, refs, svc.Package, 8)
	if err != nil {
		return nil, err
	}
	return run(ctx, svc, rep, submit)
}

func run(ctx context.Context, svc Service, rep *Report, submit bool) (*Outcome, error) {
	items, err := svc.ListRequests(ctx)
	if err != nil {
		return nil, fmt.Errorf("list existing requests: %w", err)
	}
	var existing []string
	for _, it := range items {
		if it.ArtifactType == "library" {
			existing = append(existing, it.RequestedValue)
		}
	}
	out := &Outcome{Submitted: submit, Coverage: rep, Plan: PlanRequests(rep, existing),
		Filed: []string{}, RequestIDs: []int{}, Refused: []Skip{}}
	if !submit {
		return out, nil
	}
	out.Filed, out.RequestIDs, out.Refused, err = File(ctx, svc, out.Plan.ToFile)
	if err != nil {
		return out, fmt.Errorf("filed %d of %d values before failing: %w", len(out.Filed), len(out.Plan.ToFile), err)
	}
	return out, nil
}

// File asks Echo to add the given library values (source/name=version), in batches. Echo files
// nothing from a batch when any value fails its format check, so File drops the refused values
// and retries that batch once. It returns what was filed, the request id of each batch, and
// what Echo refused; on an error it returns the progress made before it.
func File(ctx context.Context, svc Filer, values []string) (filed []string, ids []int, refused []Skip, err error) {
	filed, ids, refused = []string{}, []int{}, []Skip{}
	todo := values
	for len(todo) > 0 {
		n := min(len(todo), echoreq.MaxRequestValues)
		batch := todo[:n]
		todo = todo[n:]
		id, err := svc.CreateLibraryRequest(ctx, batch)
		var ae *echoreq.APIError
		if errors.As(err, &ae) && len(ae.Invalid) > 0 {
			bad := map[int]bool{}
			for _, iv := range ae.Invalid {
				bad[iv.Index] = true
				refused = append(refused, Skip{Value: iv.Value, Reason: iv.Reason})
			}
			var rest []string
			for i, v := range batch {
				if !bad[i] {
					rest = append(rest, v)
				}
			}
			if batch = rest; len(batch) == 0 {
				continue
			}
			id, err = svc.CreateLibraryRequest(ctx, batch)
		}
		if err != nil {
			return filed, ids, refused, err
		}
		filed = append(filed, batch...)
		ids = append(ids, id)
	}
	return filed, ids, refused, nil
}
