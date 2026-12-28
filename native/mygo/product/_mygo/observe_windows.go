package mygo

// Called on the UI thread when the app is ready.
func (a *Application) WatchBrowserExit(notify func(uint32)) func() {
	return backend().(interface{ WatchBrowserExit(func(uint32)) func() }).WatchBrowserExit(notify)
}

func (a *Application) ResetTaskbarConnection() {
	backend().(interface{ ResetTaskbarConnection() }).ResetTaskbarConnection()
}
