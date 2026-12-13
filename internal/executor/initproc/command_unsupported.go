//go:build !linux

package initproc

func platformRun(string) outcome {
	return refuse("E_UNSUPPORTED")
}
