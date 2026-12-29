package application_test

import (
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// A task in review in the brief carries the same warnings as any other.
func TestBriefMarksPrivateAndImportedReviews(t *testing.T) {
	repo, svc := submitted(t)
	repo.Plan.Tasks[0].Origin = planning.OriginIssue
	repo.Plan.Tasks[0].Source = planning.TaskSource{Doc: "https://example.test/issues/1"}
	brief, err := svc.Brief(t.Context(), "ben")
	must(t, err)
	if len(brief.InReview) != 1 || brief.InReview[0].ImportedFrom != "https://example.test/issues/1" {
		t.Fatalf("an issue's title says where it is from: %+v", brief.InReview)
	}
	joined := brief.WithPrivate(&application.TaskBrief{InReview: []application.BriefReview{{ID: "p", Private: true}}}, false)
	if len(joined.InReview) != 2 || !joined.InReview[1].Private {
		t.Fatalf("%+v", joined.InReview)
	}
}
