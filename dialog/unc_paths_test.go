package dialog

import (
	"testing"

	"github.com/alexballas/refyne/v2/storage"
)

func TestRepairListedUNCChildPath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		dirPath   string
		childPath string
		childName string
		want      string
		ok        bool
	}{
		{
			name:      "repair missing leading slash for file",
			dirPath:   "//192.168.88.100/share/media",
			childPath: "/192.168.88.100/share/media/video.mp4",
			childName: "video.mp4",
			want:      "//192.168.88.100/share/media/video.mp4",
			ok:        true,
		},
		{
			name:      "repair missing leading slash for dir",
			dirPath:   "//192.168.88.100/share/media",
			childPath: "/192.168.88.100/share/media/season1",
			childName: "season1",
			want:      "//192.168.88.100/share/media/season1",
			ok:        true,
		},
		{
			name:      "keep already valid unc path",
			dirPath:   "//192.168.88.100/share/media",
			childPath: "//192.168.88.100/share/media/video.mp4",
			childName: "video.mp4",
			want:      "",
			ok:        false,
		},
		{
			name:      "ignore non unc dir",
			dirPath:   "C:/media",
			childPath: "/media/video.mp4",
			childName: "video.mp4",
			want:      "",
			ok:        false,
		},
		{
			name:      "ignore suffix mismatch",
			dirPath:   "//192.168.88.100/share/media",
			childPath: "/192.168.88.100/share/media/other.mp4",
			childName: "video.mp4",
			want:      "",
			ok:        false,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, ok := repairListedUNCChildPath(tc.dirPath, tc.childPath, tc.childName)
			if ok != tc.ok {
				t.Fatalf("repairListedUNCChildPath() ok = %v, want %v", ok, tc.ok)
			}
			if got != tc.want {
				t.Fatalf("repairListedUNCChildPath() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestUNCPath_KeepsServersRefyneCannotParse(t *testing.T) {
	// refyne makes a valid host name the authority, and leaves others
	// (NetBIOS names with "_", WebDAV's "@SSL") in the path; both are network
	// paths, and the parent of either stops at the share.
	for _, tc := range []struct{ in, unc, parent string }{
		{"//nas/share/x", "//nas/share/x", "//nas/share"},
		{"//my_server/share/x", "//my_server/share/x", "//my_server/share"},
		{"//tenant.sharepoint.com@SSL/DavWWWRoot/x/y", "//tenant.sharepoint.com@SSL/DavWWWRoot/x/y", "//tenant.sharepoint.com@SSL/DavWWWRoot/x"},
		{"//my_server/share", "//my_server/share", ""},
		{"//nas/share/", "//nas/share/", ""},
		{"/home/u", "", ""},
	} {
		u := storage.NewFileURI(tc.in)
		if got := uncPath(u); got != tc.unc {
			t.Errorf("uncPath(%s) = %q, want %q", tc.in, got, tc.unc)
		}
		if tc.unc == "" {
			continue
		}
		parent, ok := uncParent(tc.unc)
		if parent != tc.parent || ok != (tc.parent != "") {
			t.Errorf("uncParent(%s) = %q %v, want %q", tc.unc, parent, ok, tc.parent)
		}
	}
}
