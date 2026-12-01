// coverage: measure how much of a decompressed .rec replay is understood.
//
// Every byte gets a level: unknown < framed (structure known) < probable
// (meaning guessed) < decoded (meaning confirmed). The file is read with the
// pass-1 model: a prelude (one block per section) followed by sections
// [hash][a][b][u8 0][cnt][u32 0] + entries [tick][len][0][payload]; each
// section payload is read by its grammar (see grammar_*.go). The report gives
// the levels per region (prelude + one region per section hash), the record
// types, the property hashes still unnamed, the exact-parse rate of each
// grammar and the largest not-understood runs — the work queue for reverse
// engineering.
//
// Usage:
//
//	coverage [-json out.json] [-top 20] [-dump out.bin] [-shuffle] <file.rec | dir> ...
//
// -shuffle is a control: it shuffles every entry payload (keeping the frame)
// before reading; the grammars should then accept almost nothing.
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
	"math"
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
	Key    string      `json:"key"` // e.g. "update M=0xB8", "spawn size 494"
	Count  int         `json:"count"`
	Parsed int         `json:"parsed"` // bodies read to the last byte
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
	Framed  bool                   `json:"framed"` // file model (prelude + sections) applies
	Regions []Region               `json:"regions"`
	Levels  levelCounts            `json:"levels"`
	ByRegn  map[string]levelCounts `json:"byRegion"`
	// Bytes of section entries / prelude blocks not read exactly by their grammar.
	Unparsed int `json:"unparsedBytes"`
}

type report struct {
	Files        []fileReport            `json:"files"`
	Levels       levelCounts             `json:"levels"`
	ByRegion     map[string]levelCounts  `json:"byRegion"`
	Grammars     map[string]*grammarStat `json:"grammars"`
	RecordTypes  []recordStat            `json:"recordTypes"`
	UnknownHashe []hashStat              `json:"unknownHashes"`
	LargestGaps  []gap                   `json:"largestGaps"`
	FramedRuns   []gap                   `json:"largestFramedRuns"` // structure known, meaning not
}

func main() {
	jsonOut := flag.String("json", "", "write the full report as JSON to this file")
	top := flag.Int("top", 20, "rows per ranking")
	dump := flag.String("dump", "", "write the decompressed binary of the first file here")
	minGap := flag.Int("mingap", 64, "minimum unknown run length reported as a gap")
	shuffle := flag.Bool("shuffle", false, "control: shuffle entry payloads before reading them")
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

	rep := report{ByRegion: map[string]levelCounts{}, Grammars: map[string]*grammarStat{}}
	recStats := map[string]*recordStat{}
	hashStats := map[string]*hashStat{}
	hashFiles := map[string]map[string]bool{}
	var gaps, runs []gap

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
		s.shuffle = *shuffle
		s.run()
		if !s.framed {
			fmt.Fprintf(os.Stderr, "warning: %s does not follow the prelude + sections model\n", filepath.Base(path))
		}

		fr := fileReport{Path: path, Version: version, Size: len(raw), Framed: s.framed, Regions: s.regions, ByRegn: map[string]levelCounts{}}
		for _, rg := range s.regions {
			var c levelCounts
			for i := rg.Start; i < rg.End; i++ {
				c[s.lv[i]]++
			}
			agg0 := fr.ByRegn[rg.Name]
			for l := range c {
				agg0[l] += c[l]
			}
			fr.ByRegn[rg.Name] = agg0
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
		for name, st := range s.stats {
			fr.Unparsed += int(st.Bytes - st.BytesOK)
			agg := rep.Grammars[name]
			if agg == nil {
				agg = &grammarStat{}
				rep.Grammars[name] = agg
			}
			agg.Entries += st.Entries
			agg.EntriesOK += st.EntriesOK
			agg.Bytes += st.Bytes
			agg.BytesOK += st.BytesOK
		}
		rep.Files = append(rep.Files, fr)

		// Record stats.
		for _, r := range s.records {
			st := recStats[r.key]
			if st == nil {
				st = &recordStat{Key: r.key}
				recStats[r.key] = st
			}
			st.Count++
			if r.parsed {
				st.Parsed++
			}
			for i := r.off; i < r.end; i++ {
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

		// Unknown gaps, and runs whose structure is known but not the meaning.
		gaps = append(gaps, collectRuns(s, path, levelUnknown, *minGap)...)
		runs = append(runs, collectRuns(s, path, levelFramed, *minGap)...)
		gaps, runs = trimGaps(gaps), trimGaps(runs)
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
	rep.LargestGaps, rep.FramedRuns = trimGaps(gaps), trimGaps(runs)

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

// collectRuns returns the runs of bytes at exactly level l, of at least min bytes.
func collectRuns(s *scanner, path string, l level, min int) []gap {
	var out []gap
	for i := 0; i < len(s.lv); {
		if s.lv[i] != l {
			i++
			continue
		}
		j := i
		for j < len(s.lv) && s.lv[j] == l {
			j++
		}
		if j-i >= min {
			out = append(out, gap{File: filepath.Base(path), Offset: i, Length: j - i, Region: regionLabel(s.regionAt(i)), Preview: hexPreview(s.b[i:], 32)})
		}
		i = j
	}
	return out
}

func trimGaps(g []gap) []gap {
	sort.Slice(g, func(i, j int) bool { return g[i].Length > g[j].Length })
	if len(g) > 200 {
		g = g[:200]
	}
	return g
}

// regionLabel adds the section alias to a region name ("0xE3C4A520 entity records").
func regionLabel(name string) string {
	var h uint32
	if _, err := fmt.Sscanf(name, "0x%08X", &h); err == nil {
		if a, ok := sectionAlias[h]; ok {
			return name + " " + a
		}
	}
	return name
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
	fmt.Printf("TOTAL                            %s\n", pct(rep.Levels))
	var names []string
	for name := range rep.ByRegion {
		if name != "prelude" {
			names = append(names, name)
		}
	}
	sort.Slice(names, func(i, j int) bool { return rep.ByRegion[names[i]].total() > rep.ByRegion[names[j]].total() })
	if _, ok := rep.ByRegion["prelude"]; ok {
		names = append([]string{"prelude"}, names...)
	}
	for _, name := range names {
		c := rep.ByRegion[name]
		fmt.Printf("%-32s %s  (%s, %.1f%% of file)\n", regionLabel(name), pct(c), mb(c.total()), 100*float64(c.total())/float64(rep.Levels.total()))
	}
	framed, unparsed := 0, 0
	for _, f := range rep.Files {
		if f.Framed {
			framed++
		}
		unparsed += f.Unparsed
	}
	fmt.Printf("files following the prelude + sections model: %d/%d ; bytes not read exactly by a grammar: %s\n", framed, len(rep.Files), mb(int64(unparsed)))

	fmt.Printf("\n--- Grammars: entries read exactly to the last byte ---\n")
	fmt.Printf("%-32s %10s %10s %12s %8s\n", "section", "entries", "exact", "bytes", "exact")
	var gn []string
	for name := range rep.Grammars {
		gn = append(gn, name)
	}
	sort.Slice(gn, func(i, j int) bool { return rep.Grammars[gn[i]].Bytes > rep.Grammars[gn[j]].Bytes })
	for _, name := range gn {
		g := rep.Grammars[name]
		fmt.Printf("%-32s %10d %9.3f%% %12s %7.3f%%\n", regionLabel(name), g.Entries, 100*float64(g.EntriesOK)/math.Max(1, float64(g.Entries)),
			mb(g.Bytes), 100*float64(g.BytesOK)/math.Max(1, float64(g.Bytes)))
	}

	fmt.Printf("\n--- Record types by not-understood bytes (top %d) ---\n", top)
	fmt.Printf("%-24s %8s %8s %10s %9s %9s %8s\n", "record", "count", "parsed", "bytes", "decoded", "probable", "framed")
	for i, r := range rep.RecordTypes {
		if i >= top {
			break
		}
		t := float64(r.Levels.total())
		fmt.Printf("%-24s %8d %7.1f%% %10s %8.1f%% %8.1f%% %7.1f%%\n", r.Key, r.Count, 100*float64(r.Parsed)/float64(r.Count), mb(r.Levels.total()),
			100*float64(r.Levels[3])/t, 100*float64(r.Levels[2])/t, 100*float64(r.Levels[0]+r.Levels[1])/t)
	}

	fmt.Printf("\n--- Unknown property hashes (top %d) ---\n", top)
	fmt.Printf("%-12s %4s %8s %6s  %-22s %s\n", "hash", "len", "count", "files", "regions", "sample values")
	for i, h := range rep.UnknownHashe {
		if i >= top {
			break
		}
		l := fmt.Sprint(h.Length)
		if h.Length < 0 {
			l = "ref"
		}
		fmt.Printf("%-12s %4s %8d %6d  %-22s %s\n", h.Hash, l, h.Count, h.Files, strings.Join(h.Regions, ","), strings.Join(h.Samples, " | "))
	}

	printRuns := func(title string, g []gap) {
		fmt.Printf("\n--- %s (top %d) ---\n", title, top)
		if len(g) == 0 {
			fmt.Println("(none)")
		}
		for i, x := range g {
			if i >= top {
				break
			}
			fmt.Printf("%-44s off %10d len %9d  %-30s %s\n", x.File, x.Offset, x.Length, x.Region, x.Preview)
		}
	}
	printRuns("Largest unknown gaps", rep.LargestGaps)
	printRuns("Largest framed-only runs (structure known, meaning not)", rep.FramedRuns)
}
