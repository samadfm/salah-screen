// SPDX-License-Identifier: AGPL-3.0-or-later
package main

import (
	"errors"
	"math"
	"strings"
	"time"
)

type familyWeights struct {
	FardOnTime int `json:"fardOnTime"`
	FardQaza   int `json:"fardQaza"`
	Sunnah     int `json:"sunnah"`
	Nafl       int `json:"nafl"`
}
type familyDayScore struct {
	Fard   float64 `json:"fard"`
	Sunnah float64 `json:"sunnah"`
	Nafl   float64 `json:"nafl"`
	Total  float64 `json:"total"`
	OnTime int     `json:"onTime"`
	Qaza   int     `json:"qaza"`
	Missed int     `json:"missed"`
}

var familyFardPrayers = [...]string{"fajr", "zuhr", "asr", "maghrib", "isha"}

// Scored Sunnah items: Fajr 2 before, Zuhr 4 before, Zuhr 2 after, Maghrib 2 after,
// Isha 2 after and Witr. Asr 4 before is optional and is not scored.
// The old key sunnah-zuhr keeps its meaning (Zuhr 4 before).
var familySunnahScored = [...]string{"sunnah-fajr", "sunnah-zuhr", "sunnah-zuhr-after", "sunnah-maghrib", "sunnah-isha", "sunnah-witr"}
var familySunnahKeys = [...]string{"sunnah-fajr", "sunnah-zuhr", "sunnah-zuhr-after", "sunnah-asr", "sunnah-maghrib", "sunnah-isha", "sunnah-witr"}
var familyNaflKeys = [...]string{"nafl-tahajjud", "nafl-ishraq", "nafl-duha", "nafl-awwabin", "nafl-other"}

func defaultFamilyWeights() familyWeights {
	return familyWeights{FardOnTime: 14, FardQaza: 7, Sunnah: 5, Nafl: 5}
}
func scoreFamilyDay(logs map[string]map[string]familyLog, childID, date string, weights familyWeights) familyDayScore {
	if weights.FardOnTime == 0 && weights.FardQaza == 0 && weights.Sunnah == 0 && weights.Nafl == 0 {
		weights = defaultFamilyWeights()
	}
	var out familyDayScore
	for _, p := range familyFardPrayers {
		l, ok := logs[date][childID+"|"+p]
		if !ok {
			continue
		}
		switch l.Fard {
		case "on-time":
			out.Fard += float64(weights.FardOnTime)
			out.OnTime++
		case "qaza":
			out.Fard += float64(weights.FardQaza)
			out.Qaza++
		case "missed":
			out.Missed++
		}
	}
	// The Sunnah share of the score is 4 x the Sunnah weight (20 by default),
	// spread evenly over the scored Sunnah items.
	sunnahDone := 0
	for _, k := range familySunnahScored {
		if logs[date][childID+"|"+k].Sunnah {
			sunnahDone++
		}
	}
	out.Sunnah = float64(sunnahDone) * float64(4*weights.Sunnah) / float64(len(familySunnahScored))
	for key, l := range logs[date] {
		if strings.HasPrefix(key, childID+"|") && l.Nafl > 0 {
			out.Nafl += float64(l.Nafl * weights.Nafl)
		}
	}
	if maxNafl := float64(2 * weights.Nafl); out.Nafl > maxNafl {
		out.Nafl = maxNafl
	}
	maximum := 5*max(weights.FardOnTime, weights.FardQaza) + 4*weights.Sunnah + 2*weights.Nafl
	if maximum > 0 {
		scale := 100 / float64(maximum)
		out.Fard = math.Round(float64(out.Fard)*scale*100) / 100
		out.Sunnah = math.Round(float64(out.Sunnah)*scale*100) / 100
		out.Nafl = math.Round(float64(out.Nafl)*scale*100) / 100
	}
	out.Total = math.Round(min(100, out.Fard+out.Sunnah+out.Nafl)*100) / 100
	return out
}
func familyRangeAverage(logs map[string]map[string]familyLog, childID, from, to string, weights familyWeights) (float64, int, error) {
	start, e := time.Parse("2006-01-02", from)
	if e != nil {
		return 0, 0, e
	}
	end, e := time.Parse("2006-01-02", to)
	if e != nil || end.Before(start) {
		return 0, 0, errors.New("invalid date range")
	}
	sum, n := 0.0, 0
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		sum += scoreFamilyDay(logs, childID, d.Format("2006-01-02"), weights).Total
		n++
	}
	if n == 0 {
		return 0, 0, nil
	}
	return float64(sum) / float64(n), n, nil
}
