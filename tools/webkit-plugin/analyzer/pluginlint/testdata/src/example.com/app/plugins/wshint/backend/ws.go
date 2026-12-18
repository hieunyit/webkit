package backend

import "os"

func Scratch() (string, error) {
	return os.MkdirTemp("", "x") // want `\[workspace/prefer-deps-workspace\]`
}

func ScratchFile() (*os.File, error) {
	return os.CreateTemp("", "x-*") // want `\[workspace/prefer-deps-workspace\]`
}

func Library() (string, error) {
	//webkit:allow workspace/prefer-deps-workspace the library only accepts a path on the local disk
	return os.MkdirTemp("", "lib") // want `\[suppressed\].*\[workspace/prefer-deps-workspace\]`
}
