package jvm

import (
	_ "embed" // for reportListScript
	"os"
	"path/filepath"
	"strings"
)

// reportListScript is a Gradle init script. It lists the reports that the
// coverage tasks of a run write, since a build can put them anywhere.
//
//go:embed report_list.gradle
var reportListScript []byte

// reportList has Gradle say where the reports of a run are.
type reportList struct {
	script string // Path of the init script, "" before write
	list   string // Path of the file that the script writes
}

// write puts the init script in dir, which the run needs until it's over.
func (l *reportList) write(dir string) error {
	script := filepath.Join(dir, "report_list.gradle")
	const readable = 0o600
	if err := os.WriteFile(script, reportListScript, readable); err != nil {
		return err
	}
	l.script, l.list = script, filepath.Join(dir, "reports.txt")
	return nil
}

// args are the Gradle arguments for a list of what taskName writes.
func (l *reportList) args(taskName string) []string {
	if l.script == "" {
		return nil
	}
	return []string{"--init-script", l.script, "-PcraReportTask=" + taskName, "-PcraReportList=" + l.list}
}

// xmlIsOff reports whether the script stopped the run, because none of the tasks
// writes an XML report.
func (l *reportList) xmlIsOff() bool {
	content, err := os.ReadFile(l.list)
	return err == nil && strings.TrimSpace(string(content)) == "no XML report"
}

// read returns the directory of the Gradle project that each report belongs to,
// by the path of the report. It's empty if the run didn't come far enough.
func (l *reportList) read() map[string]string {
	projects := map[string]string{}
	content, err := os.ReadFile(l.list)
	if err != nil {
		return projects
	}
	for _, line := range strings.Split(string(content), "\n") {
		if project, report, ok := strings.Cut(strings.TrimSpace(line), "\t"); ok {
			projects[report] = project
		}
	}
	return projects
}
