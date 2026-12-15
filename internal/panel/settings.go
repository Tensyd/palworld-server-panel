package panel

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Tensyd/palworld-server-panel/internal/gameini"
)

func readSettings(file string) (*gameini.Document, error) {
	data, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return gameini.Parse(string(data))
}

func (p *Panel) settingsDocument() (*gameini.Document, error) {
	current, err := readSettings(p.settings)
	if err != nil {
		return nil, err
	}
	if defaults, err := readSettings(p.defaults); err == nil {
		current.Populate(defaults)
	}
	return current, nil
}

func (p *Panel) settingsLock() (*os.File, error) {
	return lockFile(path(filepath.Dir(p.settings), "."+filepath.Base(p.settings)+".lock"), false)
}

func (p *Panel) changeSettings(changes object) (map[string]string, []string, error) {
	if len(changes) == 0 {
		return nil, nil, invalid("No data provided")
	}
	lock, err := p.settingsLock()
	if err != nil {
		return nil, nil, err
	}
	defer lock.Close()
	current, err := p.settingsDocument()
	if err != nil {
		return nil, nil, err
	}
	keys, err := current.Apply(changes)
	if err != nil {
		return nil, nil, invalid(err.Error())
	}
	if exists(p.settings) {
		if err = makedir(p.configBackups); err != nil {
			return nil, nil, err
		}
		if err = copyFile(p.settings, path(p.configBackups, "PalWorldSettings.ini."+stamp()+".bak")); err != nil {
			return nil, nil, err
		}
	}
	if err = writeFile(p.settings, []byte(current.String())); err != nil {
		return nil, nil, err
	}
	return current.Public(), keys, nil
}

func portSetting(name, fallback string) (string, error) {
	s := env(name, fallback)
	n, err := strconv.ParseUint(s, 10, 16)
	if err != nil || n == 0 {
		return "", fmt.Errorf("%s 端口无效", name)
	}
	return strconv.FormatUint(n, 10), nil
}

// ConfigureGame is also used by the game container. Deployment-owned fields
// must agree with the published ports, even when upgrading an existing INI.
func (p *Panel) ConfigureGame(docker bool) error {
	if p.rcon.Password == "" {
		return errors.New("RCON_PASSWORD is required")
	}
	lock, err := p.settingsLock()
	if err != nil {
		return err
	}
	defer lock.Close()
	source := p.settings
	fresh := !exists(source)
	if fresh {
		source = p.defaults
	}
	doc, err := readSettings(source)
	if err != nil {
		return err
	}
	password, err := gameini.Quote(p.rcon.Password)
	if err != nil {
		return err
	}
	doc.Set("RCONEnabled", "True")
	doc.Set("AdminPassword", password)
	ports := []struct{ key, variable, fallback string }{
		{"PublicPort", "PALWORLD_PORT", "8211"}, {"QueryPort", "PALWORLD_QUERY_PORT", "27015"}, {"RCONPort", "RCON_PORT", "25575"},
	}
	if flag("PALWORLD_REST_ENABLED", false) {
		doc.Set("RESTAPIEnabled", "True")
		value, err := portSetting("PALWORLD_REST_PORT", "8212")
		if err != nil {
			return err
		}
		doc.Set("RESTAPIPort", value)
	}
	for _, port := range ports {
		v, err := portSetting(port.variable, port.fallback)
		if err != nil {
			return err
		}
		doc.Set(port.key, v)
	}
	if docker {
		doc.Set("bShowPlayerList", "True")
		for _, seed := range []struct{ key, value string }{
			{"ServerName", env("SERVER_NAME", "Palworld Docker Server")},
			{"ServerDescription", env("SERVER_DESCRIPTION", "Managed by Palworld Panel")},
		} {
			if fresh || doc.Values[seed.key] == "" {
				v, err := gameini.Quote(seed.value)
				if err != nil {
					return err
				}
				doc.Set(seed.key, v)
			}
		}
		if fresh || doc.Values["ServerPlayerMaxNum"] == "" {
			if _, err = doc.Apply(object{"ServerPlayerMaxNum": env("SERVER_MAX_PLAYERS", "32")}); err != nil {
				return err
			}
		}
	}
	if err = writeFile(p.settings, []byte(doc.String())); err != nil {
		return err
	}
	user, err := readOptionalFile(p.gameUser)
	if err != nil {
		return err
	}
	if localWorld(user) == "" {
		id := p.currentWorld()
		if id == "" {
			id = strings.ToUpper(randomID())
		}
		return writeFile(p.gameUser, setWorld(user, id))
	}
	return nil
}
