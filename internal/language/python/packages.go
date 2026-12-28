package python

import "strings"

// importPackages lists the packages that provide a module whose name differs
// from theirs, the usual one first.
var importPackages = map[string][]string{
	"attr":             {"attrs"},
	"bs4":              {"beautifulsoup4"},
	"corsheaders":      {"django-cors-headers"},
	"Crypto":           {"pycryptodome", "pycrypto"},
	"cv2":              {"opencv-python", "opencv-python-headless", "opencv-contrib-python", "opencv-contrib-python-headless"},
	"dateutil":         {"python-dateutil"},
	"discord":          {"discord-py"},
	"django_filters":   {"django-filter"},
	"docx":             {"python-docx"},
	"dotenv":           {"python-dotenv"},
	"environ":          {"django-environ"},
	"faiss":            {"faiss-cpu", "faiss-gpu"},
	"fitz":             {"pymupdf"},
	"gi":               {"pygobject"},
	"git":              {"gitpython"},
	"github":           {"pygithub"},
	"google.protobuf":  {"protobuf"},
	"googleapiclient":  {"google-api-python-client"},
	"grpc":             {"grpcio"},
	"jose":             {"python-jose"},
	"jwt":              {"pyjwt"},
	"kafka":            {"kafka-python", "kafka-python-ng"},
	"ldap":             {"python-ldap"},
	"markdown_it":      {"markdown-it-py"},
	"magic":            {"python-magic"},
	"multipart":        {"python-multipart"},
	"MySQLdb":          {"mysqlclient"},
	"nacl":             {"pynacl"},
	"OpenSSL":          {"pyopenssl"},
	"PIL":              {"pillow", "pillow-simd"},
	"pkg_resources":    {"setuptools"},
	"pptx":             {"python-pptx"},
	"psycopg2":         {"psycopg2", "psycopg2-binary"},
	"pythonjsonlogger": {"python-json-logger"},
	"rest_framework":   {"djangorestframework"},
	"serial":           {"pyserial"},
	"skimage":          {"scikit-image"},
	"sklearn":          {"scikit-learn"},
	"slugify":          {"python-slugify"},
	"socks":            {"pysocks"},
	"telegram":         {"python-telegram-bot"},
	"usb":              {"pyusb"},
	"websocket":        {"websocket-client"},
	"win32api":         {"pywin32"},
	"win32con":         {"pywin32"},
	"wx":               {"wxpython"},
	"yaml":             {"pyyaml"},
	"zmq":              {"pyzmq"},
}

// packagesFor returns the packages that an import of names from an external
// module needs, and whether the project declares one of them. Without names,
// module itself is what is imported.
func (m *manifest) packagesFor(module string, names []string) (packages []string, declared bool) {
	if len(names) == 0 {
		names = []string{""}
	}
	for _, name := range names {
		found, ok := m.packageFor(strings.TrimSuffix(module+"."+name, "."))
		packages = append(packages, found)
		declared = declared || ok
	}
	return packages, declared
}

// packageFor returns the package that provides a dotted name, and whether the
// project declares it. Undeclared packages without a known name get the name
// of the top-level module.
func (m *manifest) packageFor(dotted string) (name string, declared bool) {
	top, _, _ := strings.Cut(dotted, ".")
	if m.declared[normalizeName(top)] {
		return normalizeName(top), true
	}

	// The longest match decides, so that google.cloud.storage is found as
	// google-cloud-storage.
	usual := top
	for prefix := dotted; prefix != ""; prefix = parentModule(prefix) {
		known := importPackages[prefix]
		if candidate := m.firstDeclared(known, normalizeName(prefix)); candidate != "" {
			return candidate, true
		}
		if len(known) > 0 && usual == top {
			usual = known[0]
		}
	}
	return usual, false
}

// firstDeclared returns the first declared package among the known ones, name
// itself and the usual variations of name, or "".
func (m *manifest) firstDeclared(known []string, name string) string {
	variations := []string{name, "python-" + name, "py" + name, name + "-py", name + "-python"}
	for _, candidate := range append(variations, known...) {
		if m.declared[candidate] {
			return candidate
		}
	}
	return ""
}

// parentModule returns "a.b" for "a.b.c", and "" for a top-level module.
func parentModule(module string) string {
	if i := strings.LastIndex(module, "."); i >= 0 {
		return module[:i]
	}
	return ""
}
