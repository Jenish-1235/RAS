package simulator

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Jenish-1235/ras/pkg/driver"
)

func TestATagCanNotMakeABrokenBuildBehave(t *testing.T) {
	sim := New(100)
	build := driver.Artifact{Open: func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader("sim:err=9,p95=400")), nil }}
	name, err := sim.Prepare(context.Background(), driver.Workload{}, build, driver.Options{Tag: "2,err=0,p95=1"})
	if err != nil {
		t.Fatal(err)
	}
	work := driver.Workload{Target: "staging", Service: "api"}
	if err := sim.Apply(context.Background(), work, driver.Split{Stable: name}); err != nil {
		t.Fatal(err)
	}
	if sample, err := sim.Sample(context.Background(), work, name, time.Minute); err != nil || sample.ErrorRate < 5 || sample.P95 < 300 {
		t.Fatalf("%s served %+v, %v; want the build's own errors of about 9%% and p95 of about 400 ms", name, sample, err)
	}
}

func TestAWorkloadThatRunsNothingServesNothing(t *testing.T) {
	sim := New(100)
	work := driver.Workload{Target: "staging", Service: "api"}
	if err := sim.Apply(context.Background(), work, driver.Split{}); err != nil {
		t.Fatal(err)
	}
	if sample, err := sim.Sample(context.Background(), work, "", time.Minute); err != nil || sample.Requests != 0 {
		t.Fatalf("a workload that runs nothing served %+v, %v", sample, err)
	}
}
