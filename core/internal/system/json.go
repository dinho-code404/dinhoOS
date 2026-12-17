package system

import "encoding/json"

func jsonUnmarshalImpl(raw []byte, dst any) error { return json.Unmarshal(raw, dst) }
