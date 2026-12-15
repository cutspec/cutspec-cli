package cli

import (
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/cutspec/cutspec-cli/internal/fontlib"
)

// cmdFonts prints the caption fonts bundled with the render workers, from the
// same catalog the API validates captions.font against.
func cmdFonts(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("fonts", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "Print the catalog as JSON (same as GET /v1/fonts)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *asJSON {
		_, err := fmt.Fprintln(stdout, string(fontlib.CatalogJSON()))
		return err
	}

	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tFONT\tSCRIPTS\tSTYLE\tGOOD FOR")
	for _, f := range fontlib.All() {
		id := f.ID
		if f.Default {
			id += " (default)"
		}
		name := f.Name
		if f.NameZH != f.Name {
			name += " / " + f.NameZH
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", id, name, strings.Join(f.Scripts, "+"), f.Category, f.UseFor)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	fmt.Fprint(stdout, `
All bundled fonts are open source (SIL OFL 1.1) and free to use in commercial videos.

Use one:      "captions": {"enabled": true, "font": "lxgw_wenkai"}
Your own:     "captions": {"enabled": true, "font_url": "https://.../brand.ttf"}
              (.ttf/.otf/.ttc, max 15 MB; if it has no Chinese glyphs, Chinese uses captions.font,
               default noto_sans_sc, so a Latin brand font still renders Chinese)
Latin-only fonts (inter, montserrat, poppins, bebas_neue, anton) draw Chinese with noto_sans_sc.
Size:         "font_scale": 0.5-2.0 (default 1.0 = 5.2% of the frame's shorter side)
Styles:       "preset": clean (default) | boxed | karaoke | hormozi_pop | pill_box_emoji | gradient_pop | brand_pill
`)
	return nil
}
