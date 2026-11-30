//go:build !windows

package main

import "motty/internal/workbench"

func explorerMenuCommand(args []string) (bool, error) { return false, nil }

func explorerMenuControl() *workbench.ExplorerMenu { return nil }
