package main

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"log"
	"os"
	"path/filepath"

	"github.com/osm/quake/common/lump"
	"github.com/osm/quake/common/lump/miptex"
	"github.com/osm/quake/common/lump/qpic"
	"github.com/osm/quake/common/lump/typ"
	"github.com/osm/quake/common/palette"
	"github.com/osm/quake/common/wad"
)

var (
	flagCreate   = flag.Bool("c", false, "create from dir")
	flagExtract  = flag.Bool("e", false, "extract to dir")
	flagLmpToPng = flag.Bool("l", false, "convert lmp to png")
	flagPngToLmp = flag.Bool("p", false, "convert png to lmp")
	flagHTML     = flag.Bool("m", false, "generate html from wad")
)

func main() {
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage of %s:\n", os.Args[0])
		flag.VisitAll(func(f *flag.Flag) {
			fmt.Fprintf(os.Stderr, "  -%s: %s\n", f.Name, f.Usage)
		})
	}
	flag.Parse()

	if len(os.Args) == 1 {
		flag.Usage()
		os.Exit(1)
	}

	usagef := func(format string, args ...interface{}) {
		fmt.Fprintf(os.Stderr, "Usage: "+format+"\n", args...)
		os.Exit(1)
	}

	args := flag.Args()
	switch {
	case *flagCreate:
		if len(args) != 2 {
			usagef("-c <gfx.wad> <input dir>")
		}
		create(args[0], args[1])
	case *flagExtract:
		if len(args) != 2 {
			usagef("-e <gfx.wad> <output dir>")
		}
		extract(args[0], args[1])
	case *flagLmpToPng:
		if len(args) != 2 {
			usagef("-e <file.miptex|qpic> <file.png>")
		}
		lmpToPng(args[0], args[1])
	case *flagPngToLmp:
		if len(args) != 2 {
			usagef("-e <file.png> <file.miptex|qpic>")
		}
		pngToLmp(args[0], args[1])
	case *flagHTML:
		if len(args) != 2 {
			usagef("-m <gfx.wad> <index.html>")
		}
		wadToHTML(args[0], args[1])
	default:
		flag.Usage()
	}
}

func create(wadFilePath, inputDirPath string) {
	var wadFile wad.Wad
	wadFile.Entries = make([]*wad.Entry, 0, len(wadFiles))

	toLump := func(data []byte, typ string) (lump.LumpData, error) {
		switch typ {
		case "qpic":
			return qpic.Parse(data)
		case "miptex":
			return miptex.Parse(128, 128, data)
		default:
			return nil, errors.New("unknown lump format")
		}
	}

	for _, name := range wadFiles {
		ext := "qpic"
		if name == "CONCHARS" {
			ext = "miptex"
		}

		filePath := filepath.Join(inputDirPath, name) + "." + ext
		data := mustReadFile(filePath)

		lmp, err := toLump(data, ext)
		if err != nil {
			log.Fatalf("failed to parse lump %s: %v", filePath, err)
		}

		wadFile.Entries = append(wadFile.Entries, &wad.Entry{
			Name:        name,
			Type:        lmp.Type(),
			Compression: 0,
			Lump:        lmp,
		})
	}

	mustWriteFile(wadFilePath, wadFile.Bytes())
}

func extract(wadFilePath, outputDir string) {
	data := mustReadFile(wadFilePath)

	w, err := wad.Parse(data)
	if err != nil {
		log.Fatalf("Failed to parse WAD file: %v", err)
	}

	mustMkdir(outputDir)

	for _, entry := range w.Entries {
		filename := fmt.Sprintf("%s.%s", entry.Name, entry.Type)
		path := filepath.Join(outputDir, filename)

		if err := os.WriteFile(path, entry.Lump.Bytes(), 0644); err != nil {
			log.Printf("Failed to write %s: %v", filename, err)
		}
	}
}

func lmpToPng(lmpFile, pngFile string) {
	data := mustReadFile(lmpFile)

	var exts = map[string]typ.Type{
		".qpic":   typ.QPic,
		".miptex": typ.MipTex,
	}

	ext := filepath.Ext(lmpFile)
	t, ok := exts[ext]
	if !ok {
		log.Fatalf("Unsupported lump extension: %s", ext)
	}

	parsed, err := lump.Parse(t, data)
	if err != nil {
		log.Fatalf("Failed to parse lump: %v", err)
	}

	pngData, err := parsed.ToPNG()
	if err != nil {
		log.Fatalf("Failed to encode PNG: %v", err)
	}

	mustWriteFile(pngFile, pngData)
}

func pngToLmp(pngFile, lmpFile string) {
	pngData := mustReadFile(pngFile)

	exts := map[string]func([]byte) (lump.LumpData, error){
		".qpic": func(b []byte) (lump.LumpData, error) {
			return qpic.FromPNG(b)
		},
		".miptex": func(b []byte) (lump.LumpData, error) {
			return miptex.FromPNG(b)
		},
	}

	ext := filepath.Ext(lmpFile)
	conv, ok := exts[ext]
	if !ok {
		log.Fatalf("Unsupported lump extension: %s", ext)
	}

	lmp, err := conv(pngData)
	if err != nil {
		log.Fatalf("Failed to convert PNG: %v", err)
	}

	mustWriteFile(lmpFile, lmp.Bytes())
}

func wadToHTML(wadFilePath, htmlFilePath string) {
	data := mustReadFile(wadFilePath)

	w, err := wad.Parse(data)
	if err != nil {
		log.Fatalf("Failed to parse WAD file: %v", err)
	}

	type ImageInfo struct {
		Name string
		Data string
	}

	var images []ImageInfo

	for _, name := range wadFiles {
		e := w.GetEntry(name)
		if e == nil {
			log.Printf("Failed to locate %s in WAD file", name)
			continue
		}

		var data []byte
		switch e.Lump.Type() {
		case typ.QPic:
			data = e.Lump.Bytes()
		case typ.MipTex:
			buf := new(bytes.Buffer)
			binary.Write(buf, binary.LittleEndian, uint32(128))
			binary.Write(buf, binary.LittleEndian, uint32(128))
			buf.Write(e.Lump.Bytes())
			data = buf.Bytes()
		}

		images = append(images, struct {
			Name string
			Data string
		}{
			Name: name,
			Data: base64.StdEncoding.EncodeToString(data),
		})
	}

	paletteToJSArray := func() [][3]uint8 {
		out := make([][3]uint8, len(palette.Palette))

		for i, c := range palette.Palette {
			out[i][0] = c.R
			out[i][1] = c.G
			out[i][2] = c.B
		}

		return out
	}

	tmpl := template.Must(template.New("gallery").Parse(htmlTemplate))

	var buf bytes.Buffer
	if err = tmpl.Execute(&buf, struct {
		Palette [][3]uint8
		Images  []ImageInfo
		Scale   int
	}{
		Palette: paletteToJSArray(),
		Images:  images,
		Scale:   4,
	}); err != nil {
		log.Fatalf("Failed to render template: %v\n", err)

	}

	mustWriteFile(htmlFilePath, buf.Bytes())

}

func mustReadFile(path string) []byte {
	data, err := os.ReadFile(path)
	if err != nil {
		log.Fatalf("Failed to read %s: %v", path, err)
	}

	return data
}

func mustWriteFile(path string, data []byte) {
	if err := os.WriteFile(path, data, 0644); err != nil {
		log.Fatalf("Failed to write %s: %v", path, err)
	}
}

func mustMkdir(path string) {
	if err := os.MkdirAll(path, 0755); err != nil {
		log.Fatalf("Failed to create directory %s: %v", path, err)
	}
}

var wadFiles = []string{
	"NUM_0",
	"NUM_1",
	"NUM_2",
	"NUM_3",
	"NUM_4",
	"NUM_5",
	"NUM_6",
	"NUM_7",
	"NUM_8",
	"NUM_9",
	"NUM_MINUS",
	"ANUM_0",
	"ANUM_1",
	"ANUM_2",
	"ANUM_3",
	"ANUM_4",
	"ANUM_5",
	"ANUM_6",
	"ANUM_7",
	"ANUM_8",
	"ANUM_9",
	"ANUM_MINUS",
	"NUM_SLASH",
	"NUM_COLON",
	"SBAR",
	"IBAR",
	"SCOREBAR",
	"SB_ARMOR1",
	"SB_ARMOR2",
	"SB_ARMOR3",
	"SB_ROCKET",
	"SB_SHELLS",
	"SB_NAILS",
	"SB_CELLS",
	"INV_ROCKET",
	"INV_NAILS",
	"INV_SHELLS",
	"INV_SHOTGUN",
	"INV_SSHOTGUN",
	"INV_NAILGUN",
	"INV_SNAILGUN",
	"INV_RLAUNCH",
	"INV_SRLAUNCH",
	"SB_KEY2",
	"SB_KEY1",
	"INV_LIGHTNG",
	"SBA1_KEY2",
	"SBA2_KEY2",
	"SBA3_KEY2",
	"SBA4_KEY2",
	"SBA5_KEY2",
	"SBA1_KEY1",
	"SBA2_KEY1",
	"SBA3_KEY1",
	"SBA4_KEY1",
	"SBA5_KEY1",
	"SB_INVIS",
	"SB_INVULN",
	"SB_SUIT",
	"SB_QUAD",
	"SBA1_INVIS",
	"SBA2_INVIS",
	"SBA3_INVIS",
	"SBA4_INVIS",
	"SBA5_INVIS",
	"SBA1_INVUL",
	"SBA2_INVUL",
	"SBA3_INVUL",
	"SBA4_INVUL",
	"SBA5_INVUL",
	"SBA1_SUIT",
	"SBA2_SUIT",
	"SBA3_SUIT",
	"SBA4_SUIT",
	"SBA5_SUIT",
	"SBA1_QUAD",
	"SBA2_QUAD",
	"SBA3_QUAD",
	"SBA4_QUAD",
	"SBA5_QUAD",
	"SB_SIGIL1",
	"SB_SIGIL2",
	"SB_SIGIL3",
	"SB_SIGIL4",
	"INV2_SHOTGUN",
	"INV2_SSHOTGUN",
	"INV2_NAILGUN",
	"INV2_SNAILGUN",
	"INV2_RLAUNCH",
	"INV2_SRLAUNCH",
	"INV2_LIGHTNG",
	"INVA1_SHOTGUN",
	"INVA2_SHOTGUN",
	"INVA3_SHOTGUN",
	"INVA4_SHOTGUN",
	"INVA5_SHOTGUN",
	"INVA1_SSHOTGUN",
	"INVA2_SSHOTGUN",
	"INVA3_SSHOTGUN",
	"INVA4_SSHOTGUN",
	"INVA5_SSHOTGUN",
	"INVA1_NAILGUN",
	"INVA2_NAILGUN",
	"INVA3_NAILGUN",
	"INVA4_NAILGUN",
	"INVA5_NAILGUN",
	"INVA1_SNAILGUN",
	"INVA2_SNAILGUN",
	"INVA3_SNAILGUN",
	"INVA4_SNAILGUN",
	"INVA5_SNAILGUN",
	"INVA1_RLAUNCH",
	"INVA2_RLAUNCH",
	"INVA3_RLAUNCH",
	"INVA4_RLAUNCH",
	"INVA5_RLAUNCH",
	"INVA1_SRLAUNCH",
	"INVA2_SRLAUNCH",
	"INVA3_SRLAUNCH",
	"INVA4_SRLAUNCH",
	"INVA5_SRLAUNCH",
	"INVA1_LIGHTNG",
	"INVA2_LIGHTNG",
	"INVA3_LIGHTNG",
	"INVA4_LIGHTNG",
	"INVA5_LIGHTNG",
	"FACE1",
	"FACE2",
	"FACE3",
	"FACE4",
	"FACE5",
	"FACE_P1",
	"FACE_P2",
	"FACE_P3",
	"FACE_P4",
	"FACE_P5",
	"FACE_INVIS",
	"FACE_INVUL1",
	"FACE_INVUL2",
	"FACE_INV2",
	"FACE_QUAD",
	"CONCHARS",
	"BACKTILE",
	"IN_1",
	"IN_2",
	"IN_3",
	"IN_4",
	"IN_5",
	"IN_6",
	"IN_7",
	"IN_8",
	"OUT_1",
	"OUT_2",
	"OUT_3",
	"OUT_4",
	"OUT_5",
	"OUT_6",
	"OUT_7",
	"OUT_8",
	"RAM",
	"NET",
	"TURTLE",
	"DISC",
}

const htmlTemplate = `<!DOCTYPE html>
<html>
	<head>
		<meta charset="utf-8">
		<title>gfx.wad</title>
		<style>
			body { background:#222; color:#ddd; font-family:monospace; }
			.gallery { display:flex; flex-wrap:wrap; gap:8px; margin-bottom:24px; }
			.gallery-title { margin:12px 0 6px; color:#aaa; }
			canvas { image-rendering: pixelated; border:1px solid #555; }
		</style>
	</head>
	<body>
		<div id="root"></div>
		<script>
			const palette = {{.Palette}};
			const images = {{.Images}};
			const scale = {{.Scale}};

			function base64ToArrayBuffer(base64) {
				const binary = atob(base64);
				const len = binary.length;
				const bytes = new Uint8Array(len);

				for(let i = 0; i < len; i++)
					bytes[i] = binary.charCodeAt(i);

				return bytes.buffer;
			}

			function parseQPicFromBase64(base64) {
				const buf = base64ToArrayBuffer(base64);
				const view = new DataView(buf);

				let offset = 0;

				const width = view.getInt32(offset, true);
				offset += 4;

				const height = view.getInt32(offset, true);
				offset += 4;

				const pixels = new Uint8Array(buf, offset, width * height);

				return { width, height, pixels };
			}

			function drawQPicToCanvas(image, palette, canvas, scale = 1) {
				const { name, qpic } = image;
				const { width, height, pixels } = qpic;
				canvas.width = width * scale;
				canvas.height = height * scale;
				canvas.title = name;

				const ctx = canvas.getContext("2d");
				ctx.imageSmoothingEnabled = false;

				const imageData = ctx.createImageData(width, height);
				const data = imageData.data;

				for(let i = 0; i < pixels.length; i++) {
					const idx = pixels[i];

					if(idx === 255) {
						data[i*4+3] = 0;
					} else {
						const [r, g, b] = palette[idx];
						data[i*4+0] = r;
						data[i*4+1] = g;
						data[i*4+2] = b;
						data[i*4+3] = 255;
					}
				}

				const off = document.createElement("canvas");
				off.width = width;
				off.height = height;
				off.getContext("2d").putImageData(imageData, 0, 0);
				ctx.drawImage(off, 0, 0, width * scale, height * scale);
			}

			function groupByResolution(images) {
				const groups = {};

				for (const i of images) {
					const qpic = parseQPicFromBase64(i.Data);
					const key = qpic.width + "x" + qpic.height;

					if (!groups[key])
						groups[key]=[];

					groups[key].push({ name: i.Name, qpic: qpic });
				}

				return groups;
			}

			function renderGrouped(images) {
				const root = document.getElementById("root");
				const groups = groupByResolution(images);

				const sortedKeys = Object.keys(groups).sort((a, b) => {
					const [aw, ah] = a.split("x").map(Number);
					const [bw, bh] = b.split("x").map(Number);
					return (aw * ah) - (bw * bh);
				});

				for (const resKey of sortedKeys) {
					const title = document.createElement("div");
					title.className = "gallery-title";
					title.textContent = resKey;

					const gallery = document.createElement("div");
					gallery.className = "gallery";

					for (const image of groups[resKey]) {
						const canvas = document.createElement("canvas");
						drawQPicToCanvas(image, palette, canvas, scale);
						gallery.appendChild(canvas);
					}

					root.appendChild(title);
					root.appendChild(gallery);
				}
			}

			renderGrouped(images);
		</script>
	</body>
</html>`
