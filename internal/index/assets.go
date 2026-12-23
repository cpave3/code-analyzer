package index

import (
	"path"
	"strings"

	"github.com/cameron/code-evaluator/internal/gitsrc"
)

// MaxContentBytes bounds any file read whole (a lock file, a manifest).
const MaxContentBytes = 8 << 20

// MaxDataBytes bounds a changed text file no adapter reads (JSON, a script
// in an unsupported language) that is opened to tell whether it changed.
const MaxDataBytes = 512 << 10

// assetExts are files known to be binary by their names, which are never
// opened. Others are found by their content.
var assetExts = map[string]bool{}

func init() {
	for _, group := range []string{
		"png jpg jpeg gif webp bmp tif tiff ico icns psd xcf kra exr hdr dds ktx ktx2 tga rgba avif heic", // images
		"ogg oga mp3 wav flac aac m4a opus aif aiff mid midi",                                             // sound
		"mp4 m4v mov avi mkv webm ogv",                                                                    // video
		"glb fbx blend blend1 stl 3ds usdz vox mesh anim",                                                 // models
		"ttf otf woff woff2 eot",                                                                          // fonts
		"zip gz tgz bz2 xz zst 7z rar tar jar war pck",                                                    // archives
		"exe dll so dylib a o obj lib bin wasm class pyc pdb",                                             // compiled
		"pdf doc docx xls xlsx ppt pptx sqlite sqlite3 db parquet npy npz onnx safetensors pt ckpt",       // documents and data
	} {
		for _, ext := range strings.Fields(group) {
			assetExts["."+ext] = true
		}
	}
}

func isAsset(p string) bool { return assetExts[strings.ToLower(path.Ext(p))] }

// setBinary makes a file one that is counted and never read, whatever
// language its extension names.
func (f *File) setBinary() { f.Language, f.Adapter, f.unread = "", nil, true }

// reads says what to do with a working-tree file that differs from the
// index: source is kept as it is now, so that a file another process writes
// meanwhile is judged consistently; other text is opened only to tell
// whether it changed; assets and large data are not opened.
func (b *Builder) reads(p string, size int64) gitsrc.Read {
	_, ad := b.Langs.Detect(p)
	switch {
	case ad != nil && size <= MaxParseBytes:
		return gitsrc.ReadKeep
	case ad == nil && size <= MaxDataBytes && !isAsset(p):
		return gitsrc.ReadHash
	}
	return gitsrc.ReadNone
}
