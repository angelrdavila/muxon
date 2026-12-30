package clipboard

import (
	"context"
	"encoding/json"
	"fmt"
)

// macScript prints the copied files, or else the copied picture as a PNG. It asks the
// system to turn any other kind of picture into one.
const macScript = `ObjC.import('AppKit');
function run() {
  const board = $.NSPasteboard.generalPasteboard;
  const items = board.pasteboardItems;
  const files = [];
  for (let i = 0; !items.isNil() && i < items.count; i++) {
    const address = items.objectAtIndex(i).stringForType('public.file-url');
    if (address.isNil()) continue;
    const url = $.NSURL.URLWithString(address);
    if (!url.isNil() && !url.filePathURL.isNil()) files.push(ObjC.unwrap(url.filePathURL.path));
  }
  if (files.length > 0) return JSON.stringify({files: files});
  let png = board.dataForType('public.png');
  if (png.isNil() && $.NSImage.canInitWithPasteboard(board)) {
    const image = $.NSImage.alloc.initWithPasteboard(board);
    if (!image.isNil() && !image.TIFFRepresentation.isNil()) {
      png = $.NSBitmapImageRep.imageRepWithData(image.TIFFRepresentation).representationUsingTypeProperties(4, $.NSDictionary.dictionary);
    }
  }
  if (png.isNil()) return '{}';
  return JSON.stringify({image: ObjC.unwrap(png.base64EncodedStringWithOptions(0))});
}`

func readMac(ctx context.Context) (Content, error) {
	out, err := output(ctx, "osascript", "-l", "JavaScript", "-e", macScript)
	if err != nil {
		return Content{}, err
	}
	return parseMac(out)
}

func parseMac(out []byte) (Content, error) {
	var got struct {
		Files []string `json:"files"`
		Image []byte   `json:"image"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		return Content{}, fmt.Errorf("osascript gave no clear answer about the clipboard: %w", err)
	}
	return Content{Files: got.Files, Image: got.Image}, nil
}
