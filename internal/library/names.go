package library

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

const preference = "usa world europe english"

var (
	regionOrder = strings.Fields(preference)
	technical   = regexp.MustCompile(`SGB|GB Compatible|NDSi Enhanced|Rumble Version|^MBC|^NP$|^Batteryless$`)
	tags        = regexp.MustCompile(`[([]([^()[\]]*)[)\]]`)
	disc        = regexp.MustCompile(`(?i)^(disc|disk|side) [0-9A-D]+$`)
	rev         = regexp.MustCompile(`(?i)^(rev|v) *([0-9]+(?:\.[0-9]+)*[a-z]?|[a-z])$`)
	parts       = regexp.MustCompile(`[0-9]+|[a-z]`)
	language    = regexp.MustCompile(`^[A-Z][a-z](-[A-Za-z]+)?([,+][A-Z][a-z](-[A-Za-z]+)?)*$`)
	early       = regexp.MustCompile(`(?i)^(possible )?(beta|proto(type)?|demo|sample|kiosk|tech demo|auto demo|taikenban sample rom|debug|program|test program|wi-fi kiosk|save data|promo|earlier|spaceworld)\b`)
	unofficial  = regexp.MustCompile(`(?i)^(pirate|aftermarket|homebrew|hack|gba (winter)?jam|extract|multicart rip)\b`)
	rerelease   = regexp.MustCompile(`(?i)Virtual Console|Switch|Collection|Classic Mini|Evercade|Limited Run|Retro-Bit|Museum|Steam|NP$|Capcom Town|Classics|Animal Crossing|iam8bit|Digital|LodgeNet|FamicomBox|Not for Resale|Arcade|GameCube|e-Reader|Disk Writer|Wii|Alt|Club Nintendo|Piko|QUByte|Strictly Limited|Pokemon Box|Columbus Circle|Anthology|Project EGG|ModRetro|Disney Classic Games|Imagineer|Competition Cart`)
	article     = regexp.MustCompile(`^(.+?), (the|a|an|le|la|les|l'|der|die|das|el|los|las|il)( - |: |$)`)
)

func titleKey(s string) string {
	s = strings.ToLower(norm.NFKD.String(s))
	s = article.ReplaceAllString(s, "$2 $1$3")
	for _, a := range []string{"the ", "an ", "a "} {
		if strings.HasPrefix(s, a) {
			s = s[len(a):]
			break
		}
	}
	s = strings.ReplaceAll(strings.ReplaceAll(s, " & ", " and "), " + ", " and ")
	key := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_' {
			return r
		}
		return -1
	}, s)
	if key == "" {
		return s
	}
	return key
}

const regions = "|usa|world|europe|australia|united kingdom|uk|canada|new zealand|ireland|japan|asia|taiwan|china|hong kong|korea|germany|france|spain|italy|netherlands|sweden|russia|brazil|portugal|peru|unknown|scandinavia|denmark|norway|finland|greece|poland|mexico|argentina|latin america|belgium|austria|switzerland|israel|turkey|"

type candidate struct {
	File
	metadata
	key, edition, languages           string
	revision                          []int
	rank, disc, tagCount              int
	bad, unofficial, early, rerelease bool
	extra, separate, japan            bool
}

func (f File) stem() string {
	return strings.TrimSuffix(f.Name, path.Ext(f.Name))
}

func parse(f File, m metadata) candidate {
	stem := f.stem()
	bios := strings.HasPrefix(stem, "[BIOS]")
	body := strings.TrimSpace(strings.TrimPrefix(stem, "[BIOS]"))
	title := body
	if i := strings.IndexAny(body, "(["); i > 0 {
		title = strings.TrimSpace(body[:i])
	}
	if title == "" {
		title = f.Name
	}
	v := candidate{File: f, metadata: m, key: titleKey(title), edition: stem, extra: bios || m.Category == "extras", separate: bios}
	if v.Title == "" {
		v.Title = title
	}
	region := "Unknown region"
	var areas, details []string
	var langs, english bool
	for _, match := range tags.FindAllStringSubmatch(body, -1) {
		v.tagCount++
		tag := strings.TrimSpace(match[1])
		low := strings.ToLower(tag)
		if areas == nil && !strings.Contains(low, "|") {
			list := strings.Split(low, ",")
			ok := true
			for i, a := range list {
				list[i] = strings.TrimSpace(a)
				ok = ok && strings.Contains(regions, "|"+list[i]+"|")
			}
			if ok {
				areas = list
				region = tag
				if low == "uk" {
					region = "United Kingdom"
				}
				if i := strings.LastIndex(region, ","); i >= 0 {
					region = region[:i] + " and " + strings.TrimSpace(region[i+1:])
				}
				continue
			}
		}
		switch {
		case disc.MatchString(tag):
			v.edition = strings.TrimSpace(strings.Replace(stem, match[0], "", 1))
			d := low[strings.LastIndex(low, " ")+1:]
			v.disc, _ = strconv.Atoi(d)
			if d[0] >= 'a' {
				v.disc = int(d[0]-'a') + 1
			}
		case rev.MatchString(tag):
			r := rev.FindStringSubmatch(low)
			for _, p := range parts.FindAllString(r[2], -1) {
				n, _ := strconv.Atoi(p)
				if p[0] >= 'a' {
					n = int(p[0])
				}
				v.revision = append(v.revision, n)
			}
			prefix := "revision "
			if r[1] == "v" {
				prefix = "version "
			}
			details = append(details, prefix+tag[len(tag)-len(r[2]):])
		case language.MatchString(tag):
			langs = true
			if m.Label == "" {
				v.languages = tag
			}
			for _, l := range strings.FieldsFunc(tag, func(r rune) bool { return r == ',' || r == '+' }) {
				english = english || strings.HasPrefix(l, "En")
			}
		default:
			switch {
			case tag == "b":
				v.bad = true
			case unofficial.MatchString(tag), low == "unl" && (m.Group == "" || m.Category == "extras"):
				v.unofficial = true
				v.separate = true
			case early.MatchString(tag):
				v.early = true
			case rerelease.MatchString(tag):
				v.rerelease = true
			}
			switch tag {
			case "Proto":
				tag = "Prototype"
			case "b":
				tag = "bad copy"
			case "Not for Resale":
				tag = "Not for sale"
			}
			if tag != "" && !technical.MatchString(tag) {
				details = append(details, strings.ReplaceAll(tag, " - ", ", "))
			}
		}
	}
	if !langs {
		for _, a := range areas {
			switch a {
			case "usa", "world", "europe", "australia", "united kingdom", "uk", "canada", "new zealand", "ireland":
				english = true
			}
		}
	}
	v.japan = !english && len(areas) == 1 && areas[0] == "japan"
	v.rank = len(regionOrder)
	for i, a := range regionOrder {
		if english && (a == "english" || slices.Contains(areas, a)) {
			v.rank = i
			break
		}
	}
	if v.Label == "" {
		v.Label = strings.Join(append([]string{region}, details...), ", ")
	}
	v.extra = v.extra || v.bad || v.unofficial || v.early
	return v
}

func compareFlag(a, b bool) int {
	if a == b {
		return 0
	}
	if a {
		return 1
	}
	return -1
}

func compare(a, b candidate) int {
	return cmp.Or(
		compareFlag(a.extra, b.extra),
		compareFlag(a.bad, b.bad),
		compareFlag(a.unofficial, b.unofficial),
		compareFlag(a.early, b.early),
		cmp.Compare(a.rank, b.rank),
		compareFlag(a.rerelease, b.rerelease),
		slices.Compare(b.revision, a.revision),
		cmp.Compare(a.disc, b.disc),
		cmp.Compare(a.tagCount, b.tagCount),
		cmp.Compare(a.Name, b.Name),
	)
}
