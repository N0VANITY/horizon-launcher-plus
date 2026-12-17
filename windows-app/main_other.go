//go:build !windows

package main

import (
	"fmt"
	"os"
)

// Wersja deweloperska (Linux/macOS): tylko autotest i analiza pliku.
// Właściwe GUI jest w main_windows.go i trafia do pliku .exe.
func main() {
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "--selftest" {
		report, err := runLauncherSelfTest()
		modsReport, modsErr := runSelfTest()
		fmt.Println(report)
		fmt.Println()
		fmt.Println(modsReport)
		if err != nil || modsErr != nil {
			os.Exit(1)
		}
		return
	}
	if len(args) > 0 && args[0] == "analizuj" && len(args) > 1 {
		analysis, err := analyzeFile(args[1])
		if err != nil {
			fmt.Fprintln(os.Stderr, "Błąd:", err)
			os.Exit(2)
		}
		fmt.Println(analysis.ReportText)
		return
	}
	fmt.Println(launcherName + " " + launcherVersion +
		" — GUI działa na Windows (plik .exe).")
	fmt.Println("Użycie deweloperskie: --selftest | analizuj <plik.jar|.mrpack|.hmod>")
}
