package main

import (
	"bufio"
	"encoding/json"
	"io"
)

func (c *controller) serveEvidence(name string, in io.Reader, out io.Writer) error {
	return (mcpServer{controller: c, project: name}).serve(in, out)
}

func (s mcpServer) serve(in io.Reader, out io.Writer) error {
	if s.project != "" {
		if _, err := s.readEnv(s.project); err != nil {
			return err
		}
	}
	tools, enabled := s.tools()
	sc := bufio.NewScanner(in)
	sc.Buffer(nil, 1<<20)
	enc := json.NewEncoder(out)
	type object = map[string]any
	for sc.Scan() {
		var req struct {
			ID     json.RawMessage
			Method string
			Params struct {
				Name      string
				Arguments object
			}
		}
		err := json.Unmarshal(sc.Bytes(), &req)
		if err == nil && req.ID == nil {
			continue
		}
		reply := object{"jsonrpc": "2.0", "id": req.ID}
		fail := func(code int, msg string) { reply["error"] = object{"code": code, "message": msg} }
		if err != nil {
			fail(-32700, "Invalid JSON")
		} else {
			switch req.Method {
			case "initialize":
				reply["result"] = object{"protocolVersion": "2025-06-18", "capabilities": object{"tools": object{}}, "serverInfo": object{"name": "openloop", "version": version}}
			case "ping":
				reply["result"] = object{}
			case "tools/list":
				reply["result"] = object{"tools": tools}
			case "tools/call":
				t, ok := enabled[req.Params.Name]
				a, valid := t.validate(req.Params.Arguments)
				if !ok || !valid {
					fail(-32602, "Unknown tool or invalid arguments")
					break
				}
				reply["result"] = mcpResult(s.call(t, a))
			default:
				fail(-32601, "Unknown method")
			}
		}
		if err := enc.Encode(reply); err != nil {
			return err
		}
	}
	return sc.Err()
}
