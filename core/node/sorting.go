package node

import (
	"path"
	"strings"

	"portide/core/i18n"
	"portide/core/pb"
	"portide/core/store"
)

// SortByType 报告收到的文件是否按类型放进保存目录下的子文件夹（图片、视频……），默认关闭。
func (n *Node) SortByType() bool {
	v, _, _ := n.store.GetMeta(store.MetaSortByType)
	return v == "on"
}

// SetSortByType 打开或关闭按类型整理。只影响之后收到的文件。
func (n *Node) SetSortByType(on bool) error {
	v := "off"
	if on {
		v = "on"
	}
	if err := n.store.SetMeta(store.MetaSortByType, v); err != nil {
		return err
	}
	n.notifyChange(store.ChangeSettings)
	return nil
}

// 按扩展名分的类型。
const (
	kindImage = "image"
	kindVideo = "video"
	kindAudio = "audio"
	kindDoc   = "doc"
	kindZip   = "zip"
)

var fileKinds = func() map[string]string {
	m := map[string]string{}
	add := func(kind, exts string) {
		for _, e := range strings.Fields(exts) {
			m["."+e] = kind
		}
	}
	add(kindImage, "jpg jpeg png gif heic heif webp bmp tif tiff svg avif dng raw cr2 cr3 nef arw raf orf rw2 psd")
	add(kindVideo, "mp4 mov m4v avi mkv webm wmv flv 3gp mts m2ts")
	add(kindAudio, "mp3 m4a aac wav flac ogg opus aif aiff wma amr")
	add(kindDoc, "pdf doc docx xls xlsx ppt pptx key pages numbers txt md rtf csv tsv odt ods odp epub")
	add(kindZip, "zip rar 7z tar gz tgz bz2 xz zst dmg iso")
	return m
}()

// sortFolder 返回按类型整理时这次接收要放进的子文件夹名；不整理（只有文字、发来的是文件夹、
// 类型混在一起或不认识）时返回空串，东西照旧放在保存目录下。照片和视频一起发来时放进"照片和视频"。
func sortFolder(o *pb.Offer) string {
	kinds := map[string]bool{}
	for _, it := range o.Items {
		switch it.Kind {
		case pb.ItemKind_ITEM_KIND_TEXT:
			continue
		case pb.ItemKind_ITEM_KIND_DIR:
			return "" // 文件夹保持原样，不拆开
		}
		if strings.Contains(strings.Trim(it.Path, "/"), "/") {
			return ""
		}
		k := fileKinds[strings.ToLower(path.Ext(it.Path))]
		if k == "" {
			return ""
		}
		kinds[k] = true
	}
	switch {
	case len(kinds) == 1:
		for k := range kinds {
			return kindFolder(k)
		}
	case len(kinds) == 2 && kinds[kindImage] && kinds[kindVideo]:
		return i18n.T("照片和视频")
	}
	return ""
}

func kindFolder(kind string) string {
	switch kind {
	case kindImage:
		return i18n.T("图片")
	case kindVideo:
		return i18n.T("视频")
	case kindAudio:
		return i18n.T("音频")
	case kindDoc:
		return i18n.T("文档")
	case kindZip:
		return i18n.T("压缩包")
	}
	return ""
}
