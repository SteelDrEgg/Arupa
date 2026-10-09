package files

import (
	"encoding/gob"
	"io"
	"os"
	"os/exec"
	"sync"
)

const helperArg = "--arupa-file-helper"

// ServeHelper is the private subprocess entry point, before normal CLI setup.
// Its pipes and inherited Content descriptor are supplied only by the kernel.
// The process already runs with its final OS credentials before serving calls.
func ServeHelper(args []string) bool {
	if (len(args) != 1 && len(args) != 2) || args[0] != helperArg || (len(args) == 2 && args[1] != "content") {
		return false
	}
	b := newBackend()
	defer b.close()
	enc, dec := gob.NewEncoder(os.Stdout), gob.NewDecoder(os.Stdin)
	if len(args) == 2 {
		root, err := os.OpenRoot("/dev/fd/3")
		if err != nil {
			enc.Encode(Reply{Error: fileError(err)})
			return true
		}
		b.content = root
	}
	if err := enc.Encode(Reply{}); err != nil {
		return true
	}
	for {
		var req Request
		if err := dec.Decode(&req); err != nil {
			return true
		}
		if err := enc.Encode(b.do(req)); err != nil {
			return true
		}
	}
}

type remoteEndpoint struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	input   io.WriteCloser
	output  io.ReadCloser
	encoder *gob.Encoder
	decoder *gob.Decoder
	failed  bool
}

func startHelper(id identity, content string) (endpoint, error) {
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return startHelperExecutable(executable, id, content)
}

func startHelperExecutable(executable string, id identity, content string) (endpoint, error) {
	var err error
	cmd := exec.Command(executable, helperArg)
	cmd.Env = []string{} // Helpers need neither host secrets nor service variables.
	cmd.Stderr = os.Stderr
	var contentFD *os.File
	if content != "" {
		cmd.Args = append(cmd.Args, "content")
		contentFD, err = os.Open(content)
		if err != nil {
			return nil, err
		}
		defer contentFD.Close()
	}
	if err := configureHelper(cmd, id, contentFD); err != nil {
		return nil, err
	}
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		input.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		input.Close()
		output.Close()
		return nil, err
	}
	ep := &remoteEndpoint{cmd: cmd, input: input, output: output, encoder: gob.NewEncoder(input), decoder: gob.NewDecoder(output)}
	var hello Reply
	if err := ep.decoder.Decode(&hello); err != nil {
		ep.close()
		return nil, err
	}
	if hello.Error != nil {
		ep.close()
		return nil, hello.Error
	}
	return ep, nil
}
func (e *remoteEndpoint) do(req Request) Reply {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.failed {
		return Reply{Error: failure(Closed, "file identity helper has stopped")}
	}
	var reply Reply
	err := e.encoder.Encode(req)
	if err == nil {
		err = e.decoder.Decode(&reply)
	}
	if err != nil {
		e.failed = true
		return Reply{Error: fileError(err)}
	}
	return reply
}
func (e *remoteEndpoint) close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.failed = true
	e.input.Close()
	e.output.Close()
	// Stdin EOF asks the helper to exit. Kill makes termination independent of
	// its Go shutdown path; Wait reaps the process.
	e.cmd.Process.Kill()
	e.cmd.Wait()
	return nil
}
