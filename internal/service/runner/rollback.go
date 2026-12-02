package runner

type rollbackStep struct {
	run func() error
	// retains marks a step whose failure means the resources it guards (and
	// everything pushed before it) must stay allocated for a later retry.
	retains bool
}

// rollbackStack releases resources in reverse order of acquisition.
type rollbackStack struct {
	steps []rollbackStep
}

// push registers a best-effort release step; its failure is ignored.
func (s *rollbackStack) push(run func()) {
	s.steps = append(s.steps, rollbackStep{run: func() error { run(); return nil }})
}

// pushRetaining registers a release step whose failure halts the unwind.
func (s *rollbackStack) pushRetaining(run func() error) {
	s.steps = append(s.steps, rollbackStep{run: run, retains: true})
}

// unwind runs the steps newest first. It stops at the first failing retaining
// step and returns its error; earlier steps stay unexecuted.
func (s *rollbackStack) unwind() error {
	for len(s.steps) > 0 {
		step := s.steps[len(s.steps)-1]
		s.steps = s.steps[:len(s.steps)-1]
		if err := step.run(); err != nil && step.retains {
			return err
		}
	}
	return nil
}
