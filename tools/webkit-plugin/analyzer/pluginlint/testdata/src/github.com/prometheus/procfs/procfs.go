package procfs

type Proc struct{}

func Self() (Proc, error)               { return Proc{}, nil }
func (Proc) Environ() ([]string, error) { return nil, nil }
