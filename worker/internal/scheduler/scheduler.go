package scheduler

// Scheduler is the worker's job list. The API process does not run it.
type Job struct {
	Name string
}

type Scheduler struct {
	jobs []Job
}

func New() *Scheduler { return &Scheduler{} }

func (s *Scheduler) Register(name string) {
	s.jobs = append(s.jobs, Job{Name: name})
}

func (s *Scheduler) Jobs() []Job { return append([]Job(nil), s.jobs...) }
