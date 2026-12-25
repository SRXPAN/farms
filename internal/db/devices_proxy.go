package db

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"regexp"
	"strings"
	"time"

	"farms/internal/models"
)

var wifiProxyHostPattern = regexp.MustCompile(`^[A-Za-z0-9.-]{1,253}$`)

// ValidateDeviceProxy checks a draft without persisting it or requiring a connection.
func ValidateDeviceProxy(upd DeviceMetaUpdate) error {
	return validateDeviceProxy(&upd)
}

func validateDeviceProxy(upd *DeviceMetaUpdate) error {
	upd.ProxyEnvKey = strings.TrimSpace(upd.ProxyEnvKey)
	upd.WiFiProxyHost = strings.TrimSpace(upd.WiFiProxyHost)
	if upd.ProxyEnvKey != "" && !proxyKey.MatchString(upd.ProxyEnvKey) {
		return errors.New("очікується назва PROXY_… без URL або пароля")
	}
	if upd.WiFiProxyPort < 0 || upd.WiFiProxyPort > 65535 {
		return errors.New("wifi_proxy_port має бути в межах 0..65535")
	}
	if upd.WiFiProxyHost == "" {
		if upd.WiFiProxyPort != 0 {
			return errors.New("вкажіть wifi_proxy_host для порту проксі")
		}
		return nil
	}
	if net.ParseIP(upd.WiFiProxyHost) == nil && !wifiProxyHostPattern.MatchString(upd.WiFiProxyHost) {
		return errors.New("некоректний wifi_proxy_host")
	}
	if upd.WiFiProxyPort < 1 || upd.WiFiProxyPort > 65535 {
		return errors.New("wifi_proxy_port має бути в межах 1..65535")
	}
	return nil
}

// UpdateDeviceWiFiProxy updates the Android device's proxy_env_key and Wi-Fi HTTP proxy host/port.
func (s *Store) UpdateDeviceWiFiProxy(ctx context.Context, id, proxyEnvKey, host string, port int, now time.Time) (AndroidDevice, error) {
	if !models.IsValidSafeID(id) {
		return AndroidDevice{}, errors.New("некоректний device ID")
	}
	upd := DeviceMetaUpdate{
		ProxyEnvKey:   proxyEnvKey,
		WiFiProxyHost: host,
		WiFiProxyPort: port,
	}
	if err := validateDeviceProxy(&upd); err != nil {
		return AndroidDevice{}, err
	}
	err := s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		var current string
		if err := conn.QueryRowContext(ctx, `SELECT proxy_env_key FROM android_devices WHERE id=?`, id).Scan(&current); err != nil {
			return err
		}
		if err := usableProxy(ctx, conn, upd.ProxyEnvKey, current); err != nil {
			return err
		}
		res, err := conn.ExecContext(ctx, `
UPDATE android_devices
SET proxy_env_key = ?, wifi_proxy_host = ?, wifi_proxy_port = ?, updated_at = ?
WHERE id = ? AND status <> 'BUSY'`, upd.ProxyEnvKey, upd.WiFiProxyHost, upd.WiFiProxyPort, FormatTime(now), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return sql.ErrNoRows
		}
		return nil
	})
	if err != nil {
		return AndroidDevice{}, err
	}
	return s.GetDevice(ctx, id)
}

// ListProxyDevices returns Android devices that have proxy_env_key or Wi-Fi proxy configured.
func (s *Store) ListProxyDevices(ctx context.Context) ([]AndroidDevice, error) {
	rows, err := s.reader.QueryContext(ctx, `
SELECT `+androidDeviceSelectCols+`
FROM android_devices
WHERE proxy_env_key != '' OR wifi_proxy_host != ''
ORDER BY label ASC, serial ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AndroidDevice{}
	for rows.Next() {
		d, sErr := scanAndroidDevice(rows)
		if sErr != nil {
			return nil, sErr
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
