//go:build !linux

package filehelper

import "io"

func operate(_ string, _ string, _ []string, _ io.Reader) ([]byte, error) {
	return nil, errUnsupported
}
