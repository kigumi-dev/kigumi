package printer

import "kigumi/internal/compiler/syntax"

func (p *printer) fields(fields syntax.ListView) {
	open, closing := p.bracePairAfter(p.cm.next)
	if fields.Len() == 0 {
		p.commentsOrEmpty(open, closing)
		return
	}
	p.write("{")
	p.openBraceComment(open)
	p.indent++
	for i, fv := range fields.Enumerate() {
		f := fv.AsField()
		if i > 0 && (f.Metadata().Valid() || fields.At(i-1).AsField().Metadata().Valid()) {
			p.blank()
		}
		p.flushComments(p.firstTok(f.ID()))
		p.docLines(p.t.View(f.ID()).AsDecl())
		if vis := f.Vis(); vis.Valid() {
			p.visibility(vis)
		}
		if f.Flags()&syntax.FlagMut != 0 {
			p.write("mut ")
		}
		p.write(f.Name().Text() + " ")
		p.typ(f.Type().ID())
		if meta := f.Metadata(); meta.Valid() {
			p.write(" ")
			p.metadata(meta)
		}
		p.trailing(p.lastTok(f.ID()), true)
		p.newline()
	}
	p.flushComments(closing)
	p.indent--
	p.write("}")
}

// commentsOrEmpty prints `{}` for a body with nothing in it, or the comments alone when it holds some.
func (p *printer) commentsOrEmpty(open, closing uint32) {
	if !p.hasCommentBefore(closing) {
		p.write("{}")
		return
	}
	p.write("{")
	p.openBraceComment(open)
	p.indent++
	p.flushDocComments(closing)
	p.indent--
	p.write("}")
}

func (p *printer) metadata(meta syntax.MetadataView) {
	p.write("{")
	p.openBraceComment(meta.Open().Index())
	p.indent++
	for iv := range meta.Views() {
		item := iv.AsMetaItem()
		p.flushComments(p.firstTok(item.ID()))
		p.write(item.Path().Join("."))
		if args := item.Args(); args.Valid() {
			p.write("(")
			p.exprList(args.ID())
			p.write(")")
		}
		p.trailing(p.lastTok(item.ID()), true)
		p.newline()
	}
	p.flushComments(p.lastTok(meta.ID()))
	p.indent--
	p.write("}")
}
