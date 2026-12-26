package main

import (
	"fmt"
	"io"
	"io/fs"
	"regexp"
	"slices"
	"strings"

	"github.com/jysperm/Atoll/web"
)

var (
	goLicenseHeading  = regexp.MustCompile(`^(\S+) v[^/\s]+(?:/\S+)? \((?:LICEN[CS]E|COPYING)(?:\.(?:md|txt))?\)$`)
	webLicenseHeading = regexp.MustCompile(`^(\S.*?) - [0-9]\S*(?: \(([^)]+)\))?$`)
)

func printLicenses(output io.Writer, list bool) error {
	files := web.Files()
	for _, name := range []string{"go-licenses.txt", "licenses.txt"} {
		text, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		if list {
			err = printLicenseList(output, string(text), name == "go-licenses.txt")
		} else {
			_, err = fmt.Fprintln(output, string(text))
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func printLicenseList(output io.Writer, report string, backend bool) error {
	names := []string{}
	summaries := map[string][]string{}
	for _, section := range strings.Split(report, "\n## ")[1:] {
		heading, body, _ := strings.Cut(section, "\n")
		name, summary := licenseEntry(strings.TrimSpace(heading), body, backend)
		if name == "" {
			continue
		}
		if _, exists := summaries[name]; !exists {
			names = append(names, name)
		}
		if !slices.Contains(summaries[name], summary) {
			summaries[name] = append(summaries[name], summary)
		}
	}
	for _, name := range names {
		if _, err := fmt.Fprintf(output, "%s — %s\n", name, strings.Join(summaries[name], ", ")); err != nil {
			return err
		}
	}
	return nil
}

func licenseEntry(heading, body string, backend bool) (name, summary string) {
	if backend {
		switch {
		case heading == "Atoll":
			return heading, licenseSummary(body)
		case strings.HasPrefix(heading, "Go go"):
			return "Go", licenseSummary(body)
		case heading == "rembed (modified by Atoll)":
			return "rembed", licenseSummary(body)
		case heading == "Public Suffix List":
			return heading, licenseSummary(body)
		}
		if match := goLicenseHeading.FindStringSubmatch(heading); match != nil {
			return match[1], licenseSummary(body)
		}
	} else if heading == "Vite browser runtime" {
		return heading, licenseSummary(body)
	} else if match := webLicenseHeading.FindStringSubmatch(heading); match != nil {
		switch {
		case match[2] == "ISC" && strings.Contains(body, "\nThe MIT License (MIT)"):
			return match[1], "ISC, MIT"
		case match[2] != "":
			return match[1], match[2]
		default:
			return match[1], licenseSummary(body)
		}
	}
	return "", ""
}

func licenseSummary(body string) string {
	firstLine, _, _ := strings.Cut(strings.TrimSpace(body), "\n")
	firstLine = strings.TrimSpace(firstLine)
	text := strings.ToLower(strings.Join(strings.Fields(body), " "))
	switch {
	case strings.Contains(text, "licensing transition from the mit license to the apache license"):
		return "MIT, Apache-2.0"
	case strings.Contains(text, "apache license version 2.0"):
		return "Apache-2.0"
	case strings.Contains(firstLine, "MPL-2.0"):
		return "MPL-2.0"
	case strings.Contains(strings.ToLower(firstLine), "isc license"):
		return "ISC"
	case strings.Contains(strings.ToLower(firstLine), "mit license"),
		strings.Contains(text, "permission is hereby granted, free of charge") &&
			strings.Contains(text, "the above copyright notice and this permission notice"):
		return "MIT"
	case strings.Contains(text, "redistribution and use in source and binary forms"):
		switch {
		case strings.Contains(text, "all advertising materials"):
			return "BSD-4-Clause"
		case strings.Contains(text, "neither the name"):
			return "BSD-3-Clause"
		default:
			return "BSD"
		}
	case firstLine == "":
		return "License information unavailable"
	default:
		return firstLine
	}
}
