package telegram

import (
	"bufio"
	"os"
	"strings"
)

// LoadChannelsFile reads tg_channels.txt style list (@name or -100id).
func LoadChannelsFile(path string) ([]string, error) {
	if path == "" {
		return nil, nil
	}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	out := make([]string, 0)
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, normalizeChannel(line))
	}
	return out, sc.Err()
}
