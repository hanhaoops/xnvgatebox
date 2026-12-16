package main

import "os"

func pythonCommand() string {
	const private = "/usr/local/lib/xnvgatebox-python/bin/python3"
	if info, err := os.Stat(private); err == nil && !info.IsDir() && info.Mode()&0111 != 0 {
		return private
	}
	return "python3"
}
