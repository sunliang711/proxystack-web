package configdoc

import (
	"bytes"
	"encoding/json"

	"gopkg.in/yaml.v3"
)

// UnmarshalJSON 兼容忽略旧版独立任务时区，其余未知字段仍视为错误。
func (s *BasicSettings) UnmarshalJSON(data []byte) error {
	type plain BasicSettings
	input := struct {
		*plain
		CronTimezone json.RawMessage `json:"cron_timezone"`
	}{plain: (*plain)(s)}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode(&input)
}

// UnmarshalYAML 兼容忽略旧版独立任务时区，其余未知字段仍视为错误。
func (s *BasicSettings) UnmarshalYAML(value *yaml.Node) error {
	type plain BasicSettings
	input := struct {
		*plain       `yaml:",inline"`
		CronTimezone yaml.Node `yaml:"cron_timezone"`
	}{plain: (*plain)(s)}
	data, err := yaml.Marshal(value)
	if err != nil {
		return err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	return decoder.Decode(&input)
}
