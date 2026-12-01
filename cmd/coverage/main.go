// coverage: measure how much of a decompressed .rec replay is understood.
//
// Every byte gets a level: unknown < framed (structure known) < probable
// (meaning guessed) < decoded (meaning confirmed). The report lists where the
// unknown bytes are, which record types and property hashes are still opaque,
// and the largest unknown gaps — i.e. the work queue for reverse engineering.
//
// Usage:
//
//	coverage [-json out.json] [-top 20] [-dump out.bin] <file.rec | dir> ...
//
// Directories are walked recursively for *.rec files; results are aggregated.
// -dump writes the decompressed binary of the first file (for xxd / scripts).
// The knowledge base lives in rules.go — update it whenever a field is decoded.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rs/zerolog"
	"github.com/wnc-replay/replay-tool/dissect"
)

type levelCounts [4]int64

func (c levelCounts) total() int64 { return c[0] + c[1] + c[2] + c[3] }

func (c levelCounts) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]int64{
		"unknown": c[0], "framed": c[1], "probable": c[2], "decoded": c[3], "total": c.total(),
	})
}

type recordStat struct {
	Key    string      `json:"key"` // e.g. "update 0x03B8", "spawn size 122"
	Count  int         `json:"count"`
	Levels levelCounts `json:"levels"`
}

type hashStat struct {
	Hash    string   `json:"hash"`
	Length  int      `json:"length"`
	Count   int      `json:"count"`
	Files   int      `json:"files"`
	Regions []string `json:"regions"`
	Samples []string `json:"samples"`
}

type gap struct {
	File    string `json:"file"`
	Offset  int    `json:"offset"`
	Length  int    `json:"length"`
	Region  string `json:"region"`
	Preview string `json:"preview"`
}

type fileReport struct {
	Path    string                 `json:"path"`
	Version string                 `json:"version"`
	Size    int                    `json:"size"`
	Regions []Region               `json:"regions"`
	Levels  levelCounts            `json:"levels"`
	ByRegn  map[string]levelCounts `json:"byRegion"`
	Desync  int                    `json:"desyncBytes"`
}

type report struct {
	Files        []fileReport           `json:"files"`
	Levels       levelCounts            `json:"levels"`
	ByRegion     map[string]levelCounts `json:"byRegion"`
	RecordTypes  []recordStat           `json:"recordTypes"`
	UnknownHashe []hashStat             `json:"unknownHashes"`
	LargestGaps  []gap                  `json:"largestGaps"`
}

func main() {
	jsonOut := flag.String("json", "", "write the full report as JSON to this file")
	top := flag.Int("top", 20, "rows per ranking")
	dump := flag.String("dump", "", "write the decompressed binary of the first file here")
	minGap := flag.Int("mingap", 64, "minimum unknown run length reported as a gap")
	flag.Parse()
	zerolog.SetGlobalLevel(zerolog.Disabled)
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: coverage [-json out.json] [-top N] [-dump out.bin] <file.rec|dir> ...")
		os.Exit(1)
	}
	files := collect(flag.Args())
	if len(files) == 0 {
		fmt.Fprintln(os.Stderr, "no .rec files found")
		os.Exit(1)
	}

	rep := report{ByRegion: map[string]levelCounts{}}
	recStats := map[string]*recordStat{}
	hashStats := map[string]*hashStat{}
	hashFiles := map[string]map[string]bool{}
	var gaps []gap

	for fi, path := range files {
		raw, version, err := decompress(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "skip %s: %v\n", path, err)
			continue
		}
		if fi == 0 && *dump != "" {
			if err := os.WriteFile(*dump, raw, 0o644); err != nil {
				fmt.Fprintln(os.Stderr, err)
			}
		}
		s := newScanner(raw)
		s.run()

		fr := fileReport{Path: path, Version: version, Size: len(raw), Regions: s.regions, ByRegn: map[string]levelCounts{}}
		for _, rg := range s.regions {
			var c levelCounts
			for i := rg.Start; i < rg.End; i++ {
				c[s.lv[i]]++
			}
			fr.ByRegn[rg.Name] = c
			for l := range c {
				fr.Levels[l] += c[l]
				rep.Levels[l] += c[l]
			}
			agg := rep.ByRegion[rg.Name]
			for l := range c {
				agg[l] += c[l]
			}
			rep.ByRegion[rg.Name] = agg
		}
		for _, g := range s.gaps {
			fr.Desync += g[1] - g[0]
		}
		rep.Files = append(rep.Files, fr)

		// Record stats.
		for _, r := range s.records {
			var key string
			switch {
			case r.isMrk:
				key = "frame marker (14 B)"
			case r.arch == 0x60:
				key = fmt.Sprintf("update 0x%04X", r.typ)
			case r.arch == 0x61:
				key = fmt.Sprintf("spawn size %d", r.size)
			default:
				key = fmt.Sprintf("archetype 0x%02X", r.arch)
			}
			st := recStats[key]
			if st == nil {
				st = &recordStat{Key: key}
				recStats[key] = st
			}
			st.Count++
			end := r.off + 12 + r.size
			if r.isMrk {
				end = r.off + 14
			}
			for i := r.off; i < end; i++ {
				st.Levels[s.lv[i]]++
			}
		}

		// Unknown hashes.
		for _, t := range s.tlvs {
			key := fmt.Sprintf("0x%08X/%d", t.hash, t.length)
			st := hashStats[key]
			if st == nil {
				st = &hashStat{Hash: fmt.Sprintf("0x%08X", t.hash), Length: t.length}
				hashStats[key] = st
				hashFiles[key] = map[string]bool{}
			}
			st.Count++
			hashFiles[key][path] = true
			if !contains(st.Regions, t.region) {
				st.Regions = append(st.Regions, t.region)
			}
			v := fmt.Sprintf("% x", t.value)
			if len(st.Samples) < 5 && !contains(st.Samples, v) {
				st.Samples = append(st.Samples, v)
			}
		}

		// Unknown gaps.
		for i := 0; i < len(raw); {
			if s.lv[i] != levelUnknown {
				i++
				continue
			}
			j := i
			for j < len(raw) && s.lv[j] == levelUnknown {
				j++
			}
			if j-i >= *minGap {
				gaps = append(gaps, gap{File: filepath.Base(path), Offset: i, Length: j - i, Region: s.regionAt(i), Preview: hexPreview(raw[i:], 32)})
			}
			i = j
		}
		fmt.Fprintf(os.Stderr, "[%d/%d] %s  %s\n", fi+1, len(files), filepath.Base(path), pct(fr.Levels))
	}

	for _, st := range recStats {
		rep.RecordTypes = append(rep.RecordTypes, *st)
	}
	sort.Slice(rep.RecordTypes, func(i, j int) bool {
		return rep.RecordTypes[i].Levels[0]+rep.RecordTypes[i].Levels[1] > rep.RecordTypes[j].Levels[0]+rep.RecordTypes[j].Levels[1]
	})
	for k, st := range hashStats {
		st.Files = len(hashFiles[k])
		rep.UnknownHashe = append(rep.UnknownHashe, *st)
	}
	sort.Slice(rep.UnknownHashe, func(i, j int) bool { return rep.UnknownHashe[i].Count > rep.UnknownHashe[j].Count })
	sort.Slice(gaps, func(i, j int) bool { return gaps[i].Length > gaps[j].Length })
	if len(gaps) > 200 {
		gaps = gaps[:200]
	}
	rep.LargestGaps = gaps

	printReport(&rep, *top)

	if *jsonOut != "" {
		b, _ := json.MarshalIndent(rep, "", "  ")
		if err := os.WriteFile(*jsonOut, b, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "JSON report written to %s\n", *jsonOut)
	}
}

func collect(args []string) []string {
	var out []string
	for _, a := range args {
		st, err := os.Stat(a)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			continue
		}
		if !st.IsDir() {
			out = append(out, a)
			continue
		}
		filepath.WalkDir(a, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.EqualFold(filepath.Ext(p), ".rec") {
				out = append(out, p)
			}
			return nil
		})
	}
	sort.Strings(out)
	return out
}

func decompress(path string) ([]byte, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	r, err := dissect.NewReader(f)
	if err != nil {
		return nil, "", err
	}
	var b bytes.Buffer
	r.Write(&b)
	return b.Bytes(), r.Header.GameVersion, nil
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func pct(c levelCounts) string {
	t := float64(c.total())
	if t == 0 {
		return "empty"
	}
	return fmt.Sprintf("decoded %5.1f%%  probable %5.1f%%  framed %5.1f%%  unknown %5.1f%%",
		100*float64(c[3])/t, 100*float64(c[2])/t, 100*float64(c[1])/t, 100*float64(c[0])/t)
}

func mb(n int64) string { return fmt.Sprintf("%.1f MB", float64(n)/1e6) }

func printReport(rep *report, top int) {
	fmt.Printf("\n=== COVERAGE — %d file(s), %s decompressed ===\n", len(rep.Files), mb(rep.Levels.total()))
	fmt.Printf("TOTAL      %s\n", pct(rep.Levels))
	for _, name := range []string{"prelude", "records", "tail"} {
		c, ok := rep.ByRegion[name]
		if !ok {
			continue
		}
		fmt.Printf("%-10s %s  (%s, %.1f%% of file)\n", name, pct(c), mb(c.total()), 100*float64(c.total())/float64(rep.Levels.total()))
	}
	var desync int
	for _, f := range rep.Files {
		desync += f.Desync
	}
	fmt.Printf("record-stream desync bytes: %s\n", mb(int64(desync)))

	fmt.Printf("\n--- Record types by not-understood bytes (top %d) ---\n", top)
	fmt.Printf("%-24s %8s %10s %8s %8s\n", "record", "count", "bytes", "decoded", "unknown")
	for i, r := range rep.RecordTypes {
		if i >= top {
			break
		}
		t := float64(r.Levels.total())
		fmt.Printf("%-24s %8d %10s %7.1f%% %7.1f%%\n", r.Key, r.Count, mb(r.Levels.total()),
			100*float64(r.Levels[3]+r.Levels[2])/t, 100*float64(r.Levels[0]+r.Levels[1])/t)
	}

	fmt.Printf("\n--- Unknown property hashes (top %d) ---\n", top)
	fmt.Printf("%-12s %4s %8s %6s  %-16s %s\n", "hash", "len", "count", "files", "regions", "sample values")
	for i, h := range rep.UnknownHashe {
		if i >= top {
			break
		}
		fmt.Printf("%-12s %4d %8d %6d  %-16s %s\n", h.Hash, h.Length, h.Count, h.Files, strings.Join(h.Regions, ","), strings.Join(h.Samples, " | "))
	}

	fmt.Printf("\n--- Largest unknown gaps (top %d) ---\n", top)
	for i, g := range rep.LargestGaps {
		if i >= top {
			break
		}
		fmt.Printf("%-44s off %10d len %9d  %-8s %s\n", g.File, g.Offset, g.Length, g.Region, g.Preview)
	}
}
