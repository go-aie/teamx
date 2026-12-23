package inputstream

import "encoding/json"

func ListSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"limit":{"type":"integer","minimum":1,"maximum":20},"cursor":{"type":"string","minLength":1,"maxLength":128}},"oneOf":[{"not":{"required":["cursor"]}},{"required":["cursor"],"not":{"required":["limit"]}}]}`)
}

func HistoryReadSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"stream_ref":{"type":"string","minLength":1,"maxLength":128},"limit":{"type":"integer","minimum":1,"maximum":10000},"cursor":{"type":"string","minLength":1,"maxLength":128}},"oneOf":[{"required":["stream_ref"],"not":{"required":["cursor"]}},{"required":["cursor"],"not":{"anyOf":[{"required":["stream_ref"]},{"required":["limit"]}]}}]}`)
}
