package main

import (
	"strconv"
	"strings"
	"time"
)

func strictStatus(raw string) string {
	n, err := strconv.Atoi(raw)
	if err != nil || n < 100 || n > 599 {
		return "expected an HTTP status from 100 to 599"
	}
	return ""
}

func (c *strictChecker) duration(raw string, positive bool, limit time.Duration) string {
	if c.dynamic(raw) {
		return ""
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d < 0 || positive && d == 0 {
		if positive {
			return "expected a positive duration"
		}
		return "expected a nonnegative duration"
	}
	if limit > 0 && d > limit {
		return "duration exceeds " + limit.String()
	}
	return ""
}

func (c *strictChecker) limits(id string, v []string) string {
	switch id {
	case "httpmock.count", "httpmock.countExact":
		n, err := strconv.Atoi(v[1])
		switch {
		case err != nil || n < 0:
			return "HTTP mock call count out of range"
		case id == "httpmock.countExact":
			return ""
		case n == 0:
			return `for zero calls use 'should not have been called'`
		case n == 1:
			return `for one call use 'should have been called once'`
		}
	case "httpclient.status", "httpclient.downloadStatus", "httpclient.concurrentSelect":
		return strictStatus(v[0])
	case "httpclient.namedStatus":
		return strictStatus(v[1])
	case "httpclient.concurrentStatuses":
		if !c.dynamic(v[0]) {
			statuses := strings.Split(v[0], ",")
			for _, raw := range statuses {
				raw = strings.TrimSpace(raw)
				if len(raw) != 3 || strictStatus(raw) != "" {
					return "expected comma-separated HTTP statuses from 100 to 599"
				}
			}
			if c.group > 0 && len(statuses) != c.group {
				return "expected one status per concurrent request"
			}
		}
	case "httpclient.headerAt", "httpclient.headerCount", "httpclient.streamEnd":
		n, err := strconv.Atoi(v[1])
		if err != nil {
			return "HTTP count or index out of range"
		}
		if id == "httpclient.headerAt" && n < 1 {
			return "HTTP header positions start at one"
		}
		if id == "httpclient.streamEnd" && n > 1000 {
			return "HTTP streams support at most 1000 records"
		}
	case "httpclient.cancel":
		n, err := strconv.Atoi(v[1])
		if err != nil || n < 1 || n > 1<<20 {
			return "expected a cancellation point from 1 to 1048576 body bytes"
		}
	case "httpclient.download", "httpclient.downloadBounded", "httpclient.downloadSize":
		for _, raw := range v[1:] {
			n, err := strconv.Atoi(raw)
			if err != nil || n > 64<<20 {
				return "expected a download size from 0 to 67108864 bytes"
			}
		}
	case "httpclient.size", "httpclient.sizeMinimum", "httpclient.sizeMaximum":
		if _, err := strconv.ParseInt(v[0], 10, 64); err != nil {
			return "HTTP response byte count out of range"
		}
	case "httpclient.elapsed", "httpclient.attempt", "httpclient.attemptElapsed", "httpmock.eventually", "httpmock.never":
		return c.duration(v[len(v)-1], true, 0)
	case "httpclient.timeMinimum", "httpclient.timeMaximum":
		return c.duration(v[1], false, 0)
	case "httpclient.pages", "httpclient.poll":
		return c.duration(v[len(v)-1], true, time.Minute)
	case "httpmock.windowExact", "httpmock.windowMinimum", "httpmock.windowMaximum":
		if _, err := strconv.Atoi(v[2]); err != nil {
			return "HTTP mock call count out of range"
		}
		return c.duration(v[1], true, 0)
	}
	if strings.HasPrefix(id, "httpmock.attempt") || strings.HasPrefix(id, "httpmock.service") || strings.HasPrefix(id, "httpmock.spacing") {
		n, err := strconv.Atoi(v[1])
		if err != nil || n < 1 {
			return "expected a positive HTTP mock attempt number"
		}
		switch id {
		case "httpmock.attemptStatus":
			return strictStatus(v[2])
		case "httpmock.attemptSize", "httpmock.attemptSizeMinimum", "httpmock.attemptSizeMaximum":
			if _, err := strconv.ParseInt(v[2], 10, 64); err != nil {
				return "HTTP request byte count out of range"
			}
		case "httpmock.spacingMinimum", "httpmock.spacingMaximum", "httpmock.serviceMinimum", "httpmock.serviceMaximum":
			if strings.HasPrefix(id, "httpmock.spacing") && n < 2 {
				return "start spacing requires at least a second attempt"
			}
			if !c.dynamic(v[2]) {
				d, err := time.ParseDuration(v[2])
				if err != nil || d < 0 || d%time.Millisecond != 0 {
					return "expected a nonnegative duration in whole milliseconds"
				}
			}
		}
	}
	return ""
}
