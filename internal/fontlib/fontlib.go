// Package fontlib is the catalog of caption fonts CutSpec ships with.
//
// Every font here is open source under SIL OFL 1.1, which allows bundling the
// font in the render workers and burning text set in it into customer videos,
// including commercially. The license text of each font ships next to the font
// file (see deploy/fonts). The font files themselves are never offered for
// download: under the OFL they may not be sold on their own.
//
// The catalog is a leaf package so the schema validator, the renderers, the
// HTTP API, the CLI and the MCP tools all read the same list.
package fontlib

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// DefaultID is the caption font used when the timeline names none.
const DefaultID = "noto_sans_sc"

// FallbackCJKID fills in Chinese characters and full-width punctuation that a
// Latin-only font (catalog or font_url) cannot draw.
const FallbackCJKID = "noto_sans_sc"

// BundledDir is where the worker image installs the downloaded catalog fonts.
const BundledDir = "/usr/share/fonts/cutspec"

// Font is one selectable caption font.
type Font struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	NameZH string `json:"name_zh"`
	// Family is the font's legacy family name (name table nameID 1), which is
	// what libass and fontconfig match an ASS Fontname against.
	Family      string   `json:"family"`
	Category    string   `json:"category"`
	Scripts     []string `json:"scripts"`
	Weight      string   `json:"weight"`
	License     string   `json:"license"`
	Source      string   `json:"source"`
	UseFor      string   `json:"use_for"`
	UseForZH    string   `json:"use_for_zh"`
	Default     bool     `json:"default,omitempty"`
	HasCJK      bool     `json:"-"`
	Bold        bool     `json:"-"`
	File        string   `json:"-"`
	Collection  bool     `json:"-"`
	searchPaths []string
}

// catalog lists the fonts in display order: Chinese first, then Latin.
// Family names, coverage and licenses were checked against the font files.
var catalog = []Font{
	{
		ID: "noto_sans_sc", Name: "Noto Sans SC (Source Han Sans)", NameZH: "思源黑体",
		Family: "Noto Sans CJK SC", Category: "sans", Scripts: []string{"zh-Hans", "latin"},
		Weight: "bold", License: "OFL-1.1", Source: "https://github.com/notofonts/noto-cjk",
		UseFor: "General-purpose captions and narration; the default.", UseForZH: "通用字幕、解说（默认）",
		Default: true, HasCJK: true, Bold: true, File: "NotoSansCJK-Bold.ttc", Collection: true,
		searchPaths: []string{"/usr/share/fonts/opentype/noto", "/usr/share/fonts/truetype/noto", "/usr/share/fonts/noto-cjk"},
	},
	{
		ID: "noto_serif_sc", Name: "Noto Serif SC (Source Han Serif)", NameZH: "思源宋体",
		Family: "Noto Serif CJK SC", Category: "serif", Scripts: []string{"zh-Hans", "latin"},
		Weight: "bold", License: "OFL-1.1", Source: "https://github.com/notofonts/noto-cjk",
		UseFor: "Documentaries, interviews, literary content.", UseForZH: "纪录片、访谈、文艺内容",
		HasCJK: true, Bold: true, File: "NotoSerifCJK-Bold.ttc", Collection: true,
		searchPaths: []string{"/usr/share/fonts/opentype/noto", "/usr/share/fonts/truetype/noto", "/usr/share/fonts/noto-cjk"},
	},
	{
		ID: "lxgw_wenkai", Name: "LXGW WenKai", NameZH: "霞鹜文楷",
		Family: "LXGW WenKai Medium", Category: "kai", Scripts: []string{"zh-Hans", "latin"},
		Weight: "medium", License: "OFL-1.1", Source: "https://github.com/lxgw/LxgwWenKai",
		UseFor: "Warm, calm content: lifestyle, reading, vlogs.", UseForZH: "温和、生活、读书、Vlog",
		HasCJK: true, File: "LXGWWenKai-Medium.ttf",
	},
	{
		ID: "smiley_sans", Name: "Smiley Sans", NameZH: "得意黑",
		Family: "Smiley Sans Oblique", Category: "display", Scripts: []string{"zh-Hans", "latin"},
		Weight: "oblique", License: "OFL-1.1", Source: "https://github.com/atelier-anchor/smiley-sans",
		UseFor: "Trendy titles, tech and youth content.", UseForZH: "潮流标题、科技、年轻化内容",
		HasCJK: true, File: "SmileySans-Oblique.ttf",
	},
	{
		ID: "zcool_kuaile", Name: "ZCOOL KuaiLe", NameZH: "站酷快乐体",
		Family: "ZCOOL KuaiLe", Category: "rounded", Scripts: []string{"zh-Hans", "latin"},
		Weight: "regular", License: "OFL-1.1", Source: "https://github.com/google/fonts/tree/main/ofl/zcoolkuaile",
		UseFor: "Playful, variety-show and cute styles.", UseForZH: "综艺、可爱、轻松风格",
		HasCJK: true, File: "ZCOOLKuaiLe-Regular.ttf",
	},
	{
		ID: "zcool_qingke_huangyou", Name: "ZCOOL QingKe HuangYou", NameZH: "站酷庆科黄油体",
		Family: "ZCOOL QingKe HuangYou", Category: "display", Scripts: []string{"zh-Hans", "latin"},
		Weight: "regular", License: "OFL-1.1", Source: "https://github.com/google/fonts/tree/main/ofl/zcoolqingkehuangyou",
		UseFor: "Bold headline and cover lettering.", UseForZH: "大标题、封面字",
		HasCJK: true, File: "ZCOOLQingKeHuangYou-Regular.ttf",
	},
	{
		ID: "ma_shan_zheng", Name: "Ma Shan Zheng", NameZH: "马善政毛笔楷书",
		Family: "Ma Shan Zheng", Category: "handwriting", Scripts: []string{"zh-Hans", "latin"},
		Weight: "regular", License: "OFL-1.1", Source: "https://github.com/google/fonts/tree/main/ofl/mashanzheng",
		UseFor: "Brush calligraphy for traditional Chinese style.", UseForZH: "毛笔书法、国风",
		HasCJK: true, File: "MaShanZheng-Regular.ttf",
	},
	{
		ID: "inter", Name: "Inter", NameZH: "Inter",
		Family: "Inter", Category: "sans", Scripts: []string{"latin"},
		Weight: "bold", License: "OFL-1.1", Source: "https://github.com/rsms/inter",
		UseFor: "Neutral, highly legible Latin captions.", UseForZH: "中性、易读的英文字幕",
		Bold: true, File: "Inter-Bold.ttf",
	},
	{
		ID: "montserrat", Name: "Montserrat", NameZH: "Montserrat",
		Family: "Montserrat", Category: "sans", Scripts: []string{"latin"},
		Weight: "bold", License: "OFL-1.1", Source: "https://github.com/JulietaUla/Montserrat",
		UseFor: "Geometric social-media captions.", UseForZH: "几何感的社媒英文字幕",
		Bold: true, File: "Montserrat-Bold.ttf",
	},
	{
		ID: "poppins", Name: "Poppins", NameZH: "Poppins",
		Family: "Poppins", Category: "sans", Scripts: []string{"latin"},
		Weight: "bold", License: "OFL-1.1", Source: "https://github.com/google/fonts/tree/main/ofl/poppins",
		UseFor: "Friendly, rounded geometric Latin captions.", UseForZH: "圆润友好的英文字幕",
		Bold: true, File: "Poppins-Bold.ttf",
	},
	{
		ID: "bebas_neue", Name: "Bebas Neue", NameZH: "Bebas Neue",
		Family: "Bebas Neue", Category: "display", Scripts: []string{"latin"},
		Weight: "regular", License: "OFL-1.1", Source: "https://github.com/google/fonts/tree/main/ofl/bebasneue",
		UseFor: "All-caps short-video headlines.", UseForZH: "全大写短视频标题",
		File: "BebasNeue-Regular.ttf",
	},
	{
		ID: "anton", Name: "Anton", NameZH: "Anton",
		Family: "Anton", Category: "display", Scripts: []string{"latin"},
		Weight: "regular", License: "OFL-1.1", Source: "https://github.com/google/fonts/tree/main/ofl/anton",
		UseFor: "Heavy condensed impact captions.", UseForZH: "粗壮紧凑的冲击感字幕",
		File: "Anton-Regular.ttf",
	},
}

// All returns a copy of the catalog in display order.
func All() []Font {
	out := make([]Font, len(catalog))
	copy(out, catalog)
	return out
}

// IDs returns every catalog font id in display order.
func IDs() []string {
	ids := make([]string, len(catalog))
	for i, f := range catalog {
		ids[i] = f.ID
	}
	return ids
}

// Lookup returns the catalog font with the given id.
func Lookup(id string) (Font, bool) {
	id = strings.ToLower(strings.TrimSpace(id))
	for _, f := range catalog {
		if f.ID == id {
			return f, true
		}
	}
	return Font{}, false
}

// Path returns where this font's file is installed, or "" if it is not.
// CUTSPEC_FONT_DIRS (a list separated by the OS path-list separator) is searched
// first, so local development can point at downloaded copies.
func (f Font) Path() string {
	var dirs []string
	if env := strings.TrimSpace(os.Getenv("CUTSPEC_FONT_DIRS")); env != "" {
		dirs = append(dirs, filepath.SplitList(env)...)
	}
	dirs = append(dirs, BundledDir)
	dirs = append(dirs, f.searchPaths...)
	for _, d := range dirs {
		if strings.TrimSpace(d) == "" {
			continue
		}
		p := filepath.Join(d, f.File)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}

// CatalogJSON returns the public catalog (no file paths) for the HTTP API,
// the CLI and the MCP tools.
func CatalogJSON() []byte {
	out := struct {
		Default     string `json:"default"`
		FallbackCJK string `json:"fallback_cjk"`
		Fonts       []Font `json:"fonts"`
		CustomFonts string `json:"custom_fonts"`
		LicenseNote string `json:"license_note"`
	}{
		Default:     DefaultID,
		FallbackCJK: FallbackCJKID,
		CustomFonts: "captions.font_url: an https:// .ttf/.otf/.ttc you have the rights to use (max 15 MB). It takes precedence over captions.font. If it has no Chinese glyphs, Chinese characters use captions.font (noto_sans_sc when captions.font is Latin-only); other missing glyphs are not substituted. A .ttc uses its Simplified Chinese face when present, else face 0.",
		LicenseNote: "All bundled fonts are open source under SIL OFL 1.1: free to use in commercial videos. Licensing of a font_url font is the caller's responsibility.",
	}
	out.Fonts = All()
	b, _ := json.MarshalIndent(out, "", "  ")
	return b
}
