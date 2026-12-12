package backend

func Start(work func()) {
	go work()   // want `bare go statement`
	go func() { // want `bare go statement`
		work()
	}()
}
