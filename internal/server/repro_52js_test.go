package server

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/iantanwx/loop/internal/agenthost"
	agentfake "github.com/iantanwx/loop/internal/agenthost/fake"
	"github.com/iantanwx/loop/internal/beadsx"
	"github.com/iantanwx/loop/internal/beadsx/fake"
	"github.com/iantanwx/loop/internal/config"
	"github.com/iantanwx/loop/internal/coord"
	"github.com/iantanwx/loop/internal/machine"
	"github.com/iantanwx/loop/internal/sched"
)

// factorio-52js: the scheduler's start-up tick (Scheduler.Start runs one at
// once) races newHomesWorld, which writes alpha's old session row and then
// registers the projects one by one. A tick that lists the projects after
// loop and before alpha closes the old session as unregistered: its fake
// checkout is forgotten, and its git worktree stays. The fixture's own
// tick then makes alpha's coordinator checkout at the same path, and git
// refuses the worktree. The real host removes the worktree. This test
// lands that tick at that point.
func TestRepro52jsACoordinatorCheckoutThatTheSchedulerRemovedCanBeMadeAgain(t *testing.T) {
	const cfg = "stages:\n  code-reviewer: {}\n  implementer: {}\nmerge:\n  mechanism: direct\n"
	pc, err := config.ParseProjectConfig([]byte(cfg))
	if err != nil {
		t.Fatal(err)
	}
	snap := &config.ProjectSnapshot{Config: pc, Manifest: &config.Manifest{}}
	hw := &homesWorld{repos: map[string]string{}, fail: map[string]*atomic.Bool{}}
	var ps []config.Project
	for _, id := range homesProjects {
		repo := "iantanwx/" + id
		if id == "loop" {
			repo = coord.LoopRepo
		}
		hw.repos[id] = projectRepo(t, cfg)
		hw.fail[id] = &atomic.Bool{}
		ps = append(ps, config.Project{ID: id, Repo: repo, Path: hw.repos[id]})
	}
	setRepoConfig(t, hw.repos["gamma"], false)
	w := &humanWorld{t: t, dir: instanceDir(t), bx: fake.New("tk"), clock: &testClock{now: time.Now()},
		host: agentfake.New(filepath.Join(t.TempDir(), "checkouts"), agentfake.WithQuietPeriod(time.Minute))}
	if err := w.bx.ConfigureStatuses(context.Background(), machine.Statuses()); err != nil {
		t.Fatal(err)
	}
	w.opts = Options{
		Beads:  func(string) (beadsx.Client, error) { return w.bx, nil },
		Agents: w.host,
		Sched: SchedOptions{
			Checkouts: func(project string) sched.CheckoutHost {
				return failingCheckouts{worktrees: worktrees{t: t, host: w.host, repo: hw.repos[project], project: project}, fail: hw.fail[project]}
			},
			ProjectConfig: func(context.Context, string) (*config.ProjectSnapshot, error) { return snap, nil },
			Coordinator:   &sched.CoordinatorConfig{Harness: agenthost.Claude},
			TickInterval:  time.Hour,
			BaseHead:      sched.OriginBaseHead(func() ([]config.Project, error) { return ps, nil }),
		},
		Human: HumanOptions{Now: w.clock.Now, PollInterval: 20 * time.Millisecond, WatchInterval: time.Hour},
	}
	w.start()
	hw.humanWorld = w
	hw.oldSession()
	for _, p := range ps {
		if err := w.srv.Projects.Add(context.Background(), p); err != nil {
			t.Fatal(err)
		}
		if p.ID == "loop" {
			// The start-up tick lands here: loop is registered, alpha not yet.
			if err := w.srv.Sched.Tick(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
	}
	// The tick closed the old session, as alpha was not registered. Alpha's
	// next coordinator starts in a new checkout at the same path.
	hw.tick()
	hw.session("alpha")
}
