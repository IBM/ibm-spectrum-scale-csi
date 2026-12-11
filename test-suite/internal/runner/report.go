package runner

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"strings"
)

func printResult(w io.Writer, r Result) {
	fmt.Fprintf(w, "--- %-4s %s (%.2fs)\n", r.Status, r.ID, r.Seconds)
	if r.Message != "" {
		fmt.Fprintf(w, "      %s\n", strings.ReplaceAll(r.Message, "\n", "\n      "))
	}
}

// PrintSummary writes the one-line totals.
func PrintSummary(w io.Writer, results []Result) {
	fmt.Fprintf(w, "\n%d cases: %d passed, %d failed, %d skipped\n",
		len(results), Count(results, Pass), Count(results, Fail), Count(results, Skip))
}

// WriteJSON writes the results as indented JSON.
func WriteJSON(path string, results []Result) error {
	out := struct {
		Total   int      `json:"total"`
		Passed  int      `json:"passed"`
		Failed  int      `json:"failed"`
		Skipped int      `json:"skipped"`
		Results []Result `json:"results"`
	}{len(results), Count(results, Pass), Count(results, Fail), Count(results, Skip), results}
	if out.Results == nil {
		out.Results = []Result{}
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644) //nolint:gosec // report file, not a secret
}

type junitSuite struct {
	XMLName  xml.Name    `xml:"testsuite"`
	Name     string      `xml:"name,attr"`
	Tests    int         `xml:"tests,attr"`
	Failures int         `xml:"failures,attr"`
	Skipped  int         `xml:"skipped,attr"`
	Cases    []junitCase `xml:"testcase"`
}

type junitCase struct {
	Name    string     `xml:"name,attr"`
	Time    float64    `xml:"time,attr"`
	Failure *junitText `xml:"failure,omitempty"`
	Skipped *junitText `xml:"skipped,omitempty"`
}

type junitText struct {
	Message string `xml:"message,attr"`
}

// WriteJUnit writes the results as a JUnit XML test suite.
func WriteJUnit(path string, results []Result) error {
	s := junitSuite{
		Name: "csi-api-suite", Tests: len(results),
		Failures: Count(results, Fail), Skipped: Count(results, Skip),
	}
	for _, r := range results {
		c := junitCase{Name: r.ID, Time: r.Seconds}
		switch r.Status {
		case Fail:
			c.Failure = &junitText{Message: r.Message}
		case Skip:
			c.Skipped = &junitText{Message: r.Message}
		}
		s.Cases = append(s.Cases, c)
	}
	b, err := xml.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append([]byte(xml.Header), append(b, '\n')...), 0o644) //nolint:gosec // report file, not a secret
}
