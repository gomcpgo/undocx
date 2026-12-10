// Command undocx inspects Word documents.
//
//	undocx info [-json] [-review] file.docx
//	undocx markdown [-toc] [-placeholders] [-no-comments] [-changes accept|show|reject] [-breaks] [-max BYTES] [-warnings] file.docx
//	undocx text [-toc] [-placeholders] [-no-comments] [-changes accept|show|reject] [-breaks] [-warnings] file.docx
//	undocx blocks [-toc] [-no-comments] [-changes accept|show|reject] [-breaks] file.docx
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/gomcpgo/undocx"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	var err error
	switch os.Args[1] {
	case "info":
		err = info(ctx, os.Args[2:])
	case "markdown":
		err = convert(ctx, os.Args[2:], true)
	case "text":
		err = convert(ctx, os.Args[2:], false)
	case "blocks":
		err = blocks(ctx, os.Args[2:])
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		switch {
		case errors.Is(err, undocx.ErrEncrypted):
			os.Exit(3)
		case errors.Is(err, undocx.ErrNotDOCX), errors.Is(err, undocx.ErrDamaged):
			os.Exit(2)
		}
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: undocx info [-json] [-review] file.docx")
	fmt.Fprintln(os.Stderr, "       undocx markdown [-toc] [-placeholders] [-no-comments] [-changes accept|show|reject] [-breaks] [-max BYTES] [-warnings] file.docx")
	fmt.Fprintln(os.Stderr, "       undocx text [-toc] [-placeholders] [-no-comments] [-changes accept|show|reject] [-breaks] [-warnings] file.docx")
	fmt.Fprintln(os.Stderr, "       undocx blocks [-toc] [-no-comments] [-changes accept|show|reject] [-breaks] file.docx")
	os.Exit(64)
}

type infoOutput struct {
	undocx.Info
	// Review is there when it was asked for: it takes reading the document.
	Review   *undocx.Review   `json:"review,omitempty"`
	Warnings []undocx.Warning `json:"warnings,omitempty"`
}

func info(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("info", flag.ExitOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	review := fs.Bool("review", false, "also say whether the document has comments and tracked changes, which takes reading it through")
	fs.Parse(args)
	if fs.NArg() != 1 {
		usage()
	}

	doc, err := undocx.OpenFile(ctx, fs.Arg(0), undocx.Options{})
	if err != nil {
		return err
	}
	defer doc.Close()

	out := infoOutput{Info: doc.Info()}
	if *review {
		r, err := doc.Review(ctx)
		if err != nil {
			return err
		}
		out.Review = &r
	}
	out.Warnings = doc.Warnings()
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(out)
	}

	row := func(label, value string) {
		if value != "" {
			fmt.Printf("%-17s %s\n", label+":", value)
		}
	}
	date := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.Format(time.RFC3339)
	}
	number := func(n int) string {
		if n == 0 {
			return ""
		}
		return fmt.Sprint(n)
	}
	i := out.Info
	format := i.Format
	if i.Strict {
		format += " (Strict)"
	}
	row("Format", format)
	row("Title", i.Title)
	row("Author", i.Author)
	row("Subject", i.Subject)
	row("Keywords", i.Keywords)
	row("Description", i.Description)
	row("Category", i.Category)
	row("Last modified by", i.LastModifiedBy)
	row("Revision", number(i.Revision))
	row("Created", date(i.Created))
	row("Modified", date(i.Modified))
	row("Last printed", date(i.LastPrinted))
	row("Application", i.Application)
	row("App version", i.AppVersion)
	row("Template", i.Template)
	row("Company", i.Company)
	row("Pages", number(i.Pages))
	row("Words", number(i.Words))
	row("Characters", number(i.Characters))
	row("Paragraphs", number(i.Paragraphs))
	if r := out.Review; r != nil {
		row("Comments", fmt.Sprint(r.Comments))
		changes := "no"
		if r.TrackedChanges {
			changes = "yes"
		}
		if r.TrackedChanges {
			changes = fmt.Sprintf("%d (%d insertions, %d deletions, %d moves, %d formatting)", r.Changes, r.Insertions, r.Deletions, r.Moves, r.Formatting)
		}
		row("Tracked changes", changes)
		for _, a := range r.Authors {
			name := a.Name
			if name == "" {
				name = "(no name)"
			}
			row("  by", fmt.Sprintf("%s: %d", name, a.Changes))
		}
	}
	for _, w := range out.Warnings {
		fmt.Printf("warning [%s]: %s\n", w.Code, w.Message)
	}
	return nil
}

// changesFlag adds the flag -changes to a set, and returns what it says.
func changesFlag(fs *flag.FlagSet) func() undocx.ChangeMode {
	s := fs.String("changes", "accept", "how to read tracked changes: accept, show (as marks) or reject")
	return func() undocx.ChangeMode {
		switch *s {
		case "accept":
			return undocx.AcceptAll
		case "show":
			return undocx.ShowMarkup
		case "reject":
			return undocx.RejectAll
		}
		fmt.Fprintf(os.Stderr, "-changes: %q is not accept, show or reject\n", *s)
		os.Exit(2)
		return 0
	}
}

// convert writes the document to standard output as Markdown or plain text.
func convert(ctx context.Context, args []string, markdown bool) error {
	fs := flag.NewFlagSet("convert", flag.ExitOnError)
	toc := fs.Bool("toc", false, "keep the generated table of contents")
	placeholders := fs.Bool("placeholders", false, "keep the prompts of content controls that are not filled in")
	noComments := fs.Bool("no-comments", false, "leave out the comments")
	changes := changesFlag(fs)
	breaks := fs.Bool("breaks", false, "mark page breaks and section breaks that start a new page")
	maxBytes := fs.Int("max", 0, "stop after about this many bytes (Markdown only)")
	warnings := fs.Bool("warnings", false, "print warnings to standard error")
	fs.Parse(args)
	if fs.NArg() != 1 {
		usage()
	}
	doc, err := undocx.OpenFile(ctx, fs.Arg(0), undocx.Options{})
	if err != nil {
		return err
	}
	defer doc.Close()
	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()
	read := undocx.ReadOptions{TOC: *toc, Placeholders: *placeholders, OmitComments: *noComments, TrackedChanges: changes(), Breaks: *breaks}
	if markdown {
		err = doc.WriteMarkdown(ctx, out, undocx.MarkdownOptions{ReadOptions: read, MaxBytes: *maxBytes})
	} else {
		err = doc.WriteText(ctx, out, read)
	}
	if *warnings {
		for _, w := range doc.Warnings() {
			fmt.Fprintf(os.Stderr, "warning [%s]: %s\n", w.Code, w.Message)
		}
	}
	return err
}

// blocks prints one JSON object per block: its kind, level, style, heading
// path and text. For a table the text is a line for each row, with a tab
// between cells. A note has its name, and a block that refers to notes has
// their names. A block with comments has them, each with its replies, and
// the text they are about.
func blocks(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("blocks", flag.ExitOnError)
	toc := fs.Bool("toc", false, "keep the generated table of contents")
	noComments := fs.Bool("no-comments", false, "leave out the comments")
	changes := changesFlag(fs)
	breaks := fs.Bool("breaks", false, "mark page breaks and section breaks that start a new page")
	fs.Parse(args)
	if fs.NArg() != 1 {
		usage()
	}
	doc, err := undocx.OpenFile(ctx, fs.Arg(0), undocx.Options{})
	if err != nil {
		return err
	}
	defer doc.Close()
	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()
	enc := json.NewEncoder(out)
	for b, err := range doc.Blocks(ctx, undocx.ReadOptions{TOC: *toc, OmitComments: *noComments, TrackedChanges: changes(), Breaks: *breaks}) {
		if err != nil {
			return err
		}
		out := struct {
			Kind      string   `json:"kind"`
			Level     int      `json:"level,omitempty"`
			Label     string   `json:"label,omitempty"`
			Style     string   `json:"style,omitempty"`
			Path      []string `json:"path,omitempty"`
			Rows      int      `json:"rows,omitempty"`
			Columns   int      `json:"columns,omitempty"`
			Continued bool     `json:"continued,omitempty"`
			Break     string   `json:"break,omitempty"`
			Note      string   `json:"note,omitempty"`
			Endnote   bool     `json:"endnote,omitempty"`
			Refs      []string `json:"refs,omitempty"`
			Comments  []thread `json:"comments,omitempty"`
			Text      string   `json:"text"`
		}{Kind: b.Kind.String(), Level: b.Level, Label: b.Label, Style: b.Style, Path: b.Path}
		switch b.Kind {
		case undocx.Table:
			out.Rows, out.Columns, out.Continued = len(b.Table.Rows), b.Table.Columns, b.Table.Continued
			out.Text = b.Text()
		case undocx.NewPage:
			out.Break = b.Break.String()
		case undocx.Note:
			out.Note, out.Endnote = b.Note.Name, b.Note.Endnote
			out.Text = undocx.Block{Kind: undocx.Note, Note: b.Note}.Text()
		default:
			out.Text = plain(b.Inlines)
			for _, in := range b.Inlines {
				if in.Kind == undocx.NoteRef {
					out.Refs = append(out.Refs, in.Note)
				}
			}
		}
		out.Comments = threads(b, nil)
		enc.Encode(out)
	}
	return nil
}

// thread is a comment as blocks prints it.
type thread struct {
	Author   string   `json:"author,omitempty"`
	Date     string   `json:"date,omitempty"`
	Resolved bool     `json:"resolved,omitempty"`
	Text     string   `json:"text"`
	Replies  []thread `json:"replies,omitempty"`
	// On is the text the comment is about.
	On string `json:"on,omitempty"`
}

// plain returns the text of the inlines, without the comments on them.
func plain(inlines []undocx.Inline) string {
	var text []undocx.Inline
	for _, in := range inlines {
		if in.Kind != undocx.Comment {
			text = append(text, in)
		}
	}
	return undocx.Block{Inlines: text}.Text()
}

// threads adds the comments of a block to list: those among its inlines,
// and those in the cells of a table and in the paragraphs of a note.
func threads(b undocx.Block, list []thread) []thread {
	for _, in := range b.Inlines {
		if in.Kind == undocx.Comment {
			list = append(list, one(*in.Comment))
		}
	}
	if b.Table != nil {
		for _, row := range b.Table.Rows {
			for _, c := range row.Cells {
				for _, inner := range c.Blocks {
					list = threads(inner, list)
				}
			}
		}
	}
	if b.Note != nil {
		for _, inner := range b.Note.Blocks {
			list = threads(inner, list)
		}
	}
	return list
}

func one(c undocx.CommentData) thread {
	t := thread{Author: c.Author, Resolved: c.Resolved, On: c.On}
	if !c.Date.IsZero() {
		t.Date = c.Date.Format(time.RFC3339)
	}
	var lines []string
	for _, b := range c.Blocks {
		if s := b.Text(); s != "" {
			lines = append(lines, s)
		}
	}
	t.Text = strings.Join(lines, "\n")
	for _, r := range c.Replies {
		t.Replies = append(t.Replies, one(r))
	}
	return t
}
