package docx

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"  // for the size of a GIF
	_ "image/jpeg" // for the size of a JPEG
	_ "image/png"  // for the size of a PNG
	"path"
)

const (
	// perPixel and perTwip are how many of the units for a picture there are in a pixel, at 96
	// pixels to an inch, and in a twentieth of a point.
	perPixel = 9525
	perTwip  = 635
)

// picture is a picture in the document. relation is empty if it can't be shown.
type picture struct {
	file, relation string
	content        []byte
	width, height  int
}

// picture writes a picture, or its alt text.
func (d *writer) picture(name, alt string, look look) {
	shown := d.open(name)
	if shown.relation == "" {
		if alt == "" {
			alt = path.Base(name)
		}
		d.write(alt, look)
		return
	}
	d.flush()
	d.drawn++
	width, height := fit(shown, d.room)
	size := fmt.Sprintf(`cx="%d" cy="%d"`, width, height)
	d.printf(`<w:r><w:drawing><wp:inline distT="0" distB="0" distL="0" distR="0"><wp:extent %s/><wp:docPr id="%d" name="Picture %d" descr="%s"/><wp:cNvGraphicFramePr><a:graphicFrameLocks noChangeAspect="1"/></wp:cNvGraphicFramePr>`, size, d.drawn, d.drawn, escape(alt))
	d.printf(`<a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:pic><pic:nvPicPr><pic:cNvPr id="%d" name="%s"/><pic:cNvPicPr/></pic:nvPicPr><pic:blipFill><a:blip r:embed="%s"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill>`, d.drawn, shown.file, shown.relation)
	d.printf(`<pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext %s/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing></w:r>`, size)
}

// open returns the picture of a name, which is in the document once.
func (d *writer) open(name string) *picture {
	if known := d.pictures[name]; known != nil {
		return known
	}
	opened := &picture{}
	d.pictures[name] = opened
	if d.image == nil || name == "" {
		return opened
	}
	content, err := d.image(name)
	if err != nil {
		return opened
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(content))
	if err != nil || config.Width <= 0 || config.Height <= 0 || format != "png" && format != "jpeg" && format != "gif" {
		return opened
	}
	d.media = append(d.media, opened)
	opened.file = fmt.Sprintf("image%d.%s", len(d.media), format)
	opened.content, opened.width, opened.height = content, config.Width, config.Height
	opened.relation = d.relate("image", "media/"+opened.file, false)
	return opened
}

// fit returns the size of a picture so that it fits in a width and on a page.
func fit(shown *picture, room int) (width, height int) {
	w, h := float64(shown.width)*perPixel, float64(shown.height)*perPixel
	scale := min(1, float64(room)*perTwip/w, textHeight*perTwip/h)
	return max(int(w*scale), 1), max(int(h*scale), 1)
}
