package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/spf13/viper"
)

// FileName is the name of a project's config file.
const FileName = ".cra.yaml"

// fileNames are the names that only CRA's config file has, the preferred first.
var fileNames = []string{FileName, ".cra.yml"}

// ownSections are the settings that tell CRA's config file from an app's. The
// others, such as language and storage, have names that an app can use too.
var ownSections = []string{"analysis", "comparison", "custom_metrics", "custom_rules"}

// ownSectionLine finds those in a file that isn't valid YAML.
var ownSectionLine = regexp.MustCompile(`(?mi)^(?:` + strings.Join(ownSections, "|") + `)[ \t]*:`)

// readConfigFile reads configPath or, if it's empty, the first of .cra.yaml and
// config.yaml in the current directory and ~/.cra/config.yaml. The result holds
// only the file's values and is empty when there is no file.
//
// Many apps have a config.yaml of their own. If the one in the current
// directory looks like that, it isn't used, and skipped says why.
func readConfigFile(configPath string) (file *viper.Viper, skipped string, err error) {
	if configPath != "" {
		file, err = readNamed(configPath)
		return file, "", err
	}
	for _, name := range fileNames {
		if _, err := os.Stat(name); err == nil {
			file, err = readNamed(name)
			return file, "", err
		}
	}

	file, err = readDefaultName(".")
	if reason := notOurs(file, err); reason != "" {
		skipped = fmt.Sprintf("%s was skipped, because it looks like the config of another program (%s). If it is for CRA, rename it to %s",
			filepath.Base(file.ConfigFileUsed()), reason, FileName)
	} else if err != nil || file.ConfigFileUsed() != "" {
		return file, "", err
	}
	if home, homeErr := os.UserHomeDir(); homeErr == nil {
		file, err = readDefaultName(filepath.Join(home, ".cra"))
		return file, skipped, err
	}
	return viper.New(), skipped, nil
}

// readNamed reads the config file at path.
func readNamed(path string) (*viper.Viper, error) {
	v := viper.New()
	if absolute, err := filepath.Abs(path); err == nil && slices.Contains(fileNames, path) {
		path = absolute // like the paths of the files that viper finds
	}
	v.SetConfigFile(path)
	return v, read(v)
}

// readDefaultName reads config.yaml in dir, if there is one.
func readDefaultName(dir string) (*viper.Viper, error) {
	v := viper.New()
	v.SetConfigName("config")
	v.SetConfigType("yaml")
	v.AddConfigPath(dir)
	return v, read(v)
}

// read reads the file that v is set up for. Finding none is not an error.
func read(v *viper.Viper) error {
	err := v.ReadInConfig()
	if errors.As(err, new(viper.ConfigFileNotFoundError)) {
		return nil
	}
	if err != nil {
		return fileProblem(v.ConfigFileUsed(), err)
	}
	return nil
}

// notOurs returns what shows that a file named config.yaml isn't CRA's: a
// setting that CRA can't use, in a file with no section that only CRA has. It
// returns "" for a file that is or can be CRA's. readErr is why it can't be read.
func notOurs(file *viper.Viper, readErr error) string {
	path := file.ConfigFileUsed()
	if path == "" {
		return ""
	}
	if readErr != nil {
		content, err := os.ReadFile(path)
		if err != nil || ownSectionLine.Match(content) {
			return ""
		}
		return relativeTo(path, readErr.Error())
	}
	if slices.ContainsFunc(ownSections, file.InConfig) || namesPreset(file) {
		return ""
	}

	var found findings
	found.checkFile(file)
	problems := slices.Concat(found.errors, found.unknown)
	if len(problems) == 0 {
		return ""
	}
	first := slices.MinFunc(problems, func(a, b Problem) int { return a.Line - b.Line })
	return relativeTo(path, first.String())
}

// namesPreset reports whether the file has a preset that exists.
func namesPreset(file *viper.Viper) bool {
	_, err := LoadPreset(file.GetString("preset"), filepath.Dir(file.ConfigFileUsed()))
	return err == nil
}

// relativeTo shortens the path of the file in text to its name.
func relativeTo(path, text string) string {
	return strings.ReplaceAll(text, path, filepath.Base(path))
}
