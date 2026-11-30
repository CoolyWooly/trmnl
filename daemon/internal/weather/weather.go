// Package weather fetches the forecast from Open-Meteo (no API key needed).
package weather

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

type Current struct {
	Temp      float64
	FeelsLike float64
	Humidity  int
	Wind      float64 // m/s
	Code      int     // WMO weather code
	IsDay     bool
}

type Hour struct {
	Time  time.Time
	Temp  float64
	Code  int
	IsDay bool
}

type Day struct {
	Date time.Time
	Max  float64
	Min  float64
	Code int
}

type Forecast struct {
	Current Current
	Hourly  []Hour
	Daily   []Day
	Fetched time.Time
}

type apiResp struct {
	UTCOffset int `json:"utc_offset_seconds"`
	Current   struct {
		Temp      float64 `json:"temperature_2m"`
		FeelsLike float64 `json:"apparent_temperature"`
		Humidity  int     `json:"relative_humidity_2m"`
		Wind      float64 `json:"wind_speed_10m"`
		Code      int     `json:"weather_code"`
		IsDay     int     `json:"is_day"`
	} `json:"current"`
	Hourly struct {
		Time  []string  `json:"time"`
		Temp  []float64 `json:"temperature_2m"`
		Code  []int     `json:"weather_code"`
		IsDay []int     `json:"is_day"`
	} `json:"hourly"`
	Daily struct {
		Time []string  `json:"time"`
		Max  []float64 `json:"temperature_2m_max"`
		Min  []float64 `json:"temperature_2m_min"`
		Code []int     `json:"weather_code"`
	} `json:"daily"`
}

func Fetch(ctx context.Context, lat, lon float64, loc *time.Location) (*Forecast, error) {
	q := url.Values{}
	q.Set("latitude", fmt.Sprintf("%.4f", lat))
	q.Set("longitude", fmt.Sprintf("%.4f", lon))
	q.Set("current", "temperature_2m,apparent_temperature,relative_humidity_2m,weather_code,wind_speed_10m,is_day")
	q.Set("hourly", "temperature_2m,weather_code,is_day")
	q.Set("daily", "weather_code,temperature_2m_max,temperature_2m_min")
	q.Set("wind_speed_unit", "ms")
	q.Set("timezone", "auto")
	q.Set("forecast_days", "3")

	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", "https://api.open-meteo.com/v1/forecast?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("open-meteo: HTTP %d", resp.StatusCode)
	}
	var r apiResp
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return nil, fmt.Errorf("open-meteo: %w", err)
	}

	// Times come in the location's own zone; convert them to the Mac's.
	zone := time.FixedZone("forecast", r.UTCOffset)
	f := &Forecast{
		Current: Current{
			Temp: r.Current.Temp, FeelsLike: r.Current.FeelsLike, Humidity: r.Current.Humidity,
			Wind: r.Current.Wind, Code: r.Current.Code, IsDay: r.Current.IsDay == 1,
		},
		Fetched: time.Now(),
	}
	for i, ts := range r.Hourly.Time {
		t, err := time.ParseInLocation("2006-01-02T15:04", ts, zone)
		t = t.In(loc)
		if err != nil || i >= len(r.Hourly.Temp) || i >= len(r.Hourly.Code) || i >= len(r.Hourly.IsDay) {
			continue
		}
		f.Hourly = append(f.Hourly, Hour{Time: t, Temp: r.Hourly.Temp[i], Code: r.Hourly.Code[i], IsDay: r.Hourly.IsDay[i] == 1})
	}
	for i, ds := range r.Daily.Time {
		t, err := time.ParseInLocation("2006-01-02", ds, zone)
		if err != nil || i >= len(r.Daily.Max) || i >= len(r.Daily.Min) || i >= len(r.Daily.Code) {
			continue
		}
		f.Daily = append(f.Daily, Day{Date: t, Max: r.Daily.Max[i], Min: r.Daily.Min[i], Code: r.Daily.Code[i]})
	}
	return f, nil
}

// Describe returns a short Russian description of a WMO weather code.
func Describe(code int) string {
	switch code {
	case 0:
		return "Ясно"
	case 1:
		return "Почти ясно"
	case 2:
		return "Переменная облачность"
	case 3:
		return "Пасмурно"
	case 45:
		return "Туман"
	case 48:
		return "Изморозь"
	case 51, 53, 55:
		return "Морось"
	case 56, 57:
		return "Ледяная морось"
	case 61:
		return "Небольшой дождь"
	case 63:
		return "Дождь"
	case 65:
		return "Сильный дождь"
	case 66, 67:
		return "Ледяной дождь"
	case 71:
		return "Небольшой снег"
	case 73:
		return "Снег"
	case 75:
		return "Сильный снег"
	case 77:
		return "Снежная крупа"
	case 80:
		return "Небольшой ливень"
	case 81:
		return "Ливень"
	case 82:
		return "Сильный ливень"
	case 85:
		return "Снегопад"
	case 86:
		return "Сильный снегопад"
	case 95:
		return "Гроза"
	case 96, 99:
		return "Гроза с градом"
	}
	return "—"
}

// Icon kinds used by the renderer.
type Icon int

const (
	IconClear Icon = iota
	IconPartly
	IconCloudy
	IconFog
	IconDrizzle
	IconRain
	IconSleet
	IconSnow
	IconThunder
)

func IconFor(code int) Icon {
	switch {
	case code <= 1:
		return IconClear
	case code == 2:
		return IconPartly
	case code == 3:
		return IconCloudy
	case code == 45 || code == 48:
		return IconFog
	case code >= 51 && code <= 55:
		return IconDrizzle
	case code == 56 || code == 57 || code == 66 || code == 67:
		return IconSleet
	case (code >= 61 && code <= 65) || (code >= 80 && code <= 82):
		return IconRain
	case (code >= 71 && code <= 77) || code == 85 || code == 86:
		return IconSnow
	case code >= 95:
		return IconThunder
	}
	return IconCloudy
}
