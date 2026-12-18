package v1

import (
	"bytes"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/openebs/openebs-e2e/common/e2e_config"
)

func GetPluginPath() string {
	// Use kubectl plugin path in preference
	if e2e_config.GetConfig().KubectlPluginPath != "" {
		return e2e_config.GetConfig().KubectlPluginPath
	}
	// path to kubectl plugin is not specified, fall back
	// to using plugin directory and configured plugin file name
	if e2e_config.GetConfig().KubectlPluginDir == "" {
		panic("unspecified location of kubectl plugin")
	}
	pluginpath := fmt.Sprintf("%s/%s",
		e2e_config.GetConfig().KubectlPluginDir,
		e2e_config.GetConfig().Product.KubectlPluginName)
	return pluginpath
}

// GetPluginVersion returns the kubectl-maystor plugin version
// this function uses the kubectl-mayastor --version command
// and filter the output to get plugin version using `awk`
func GetPluginVersion() (string, error) {
	kubectlPlugin := GetPluginPath()

	// Define the kubectl-mayastor command with the "--version" flag
	cmd := exec.Command(kubectlPlugin, "--version")

	// Create a pipe to capture the command's output
	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("error running kubectl-mayastor --version, err:%v", err)
	}

	// Create an 'awk' command to extract the 6th column which is the plugin version
	// sample output for the command:-
	// # ./kubectl-mayastor --version
	// Kubectl Plugin (kubectl-mayastor) revision 571addcb58dd (2.5.0-0-main-unstable-2023-10-18-06-53-15-0+0)
	awkCmd := exec.Command("awk", "{print $6}")
	awkCmd.Stdin = strings.NewReader(string(output))

	// Capture the output of the 'awk' command
	awkOutput, err := awkCmd.Output()
	if err != nil {
		return "", fmt.Errorf("error running in awk command to filter plugin-version, err:%v", err)
	}

	if len(string(awkOutput)) == 0 {
		return "", fmt.Errorf("plugin version is empty in the output of kubectl-mayastor --version")
	}

	return string(awkOutput), nil
}

func CheckPluginError(jsonInput []byte, err error) error {
	// json error output trumps, error input
	if strings.Contains(string(jsonInput), ErrOutput) {
		return fmt.Errorf("%s", string(jsonInput))
	}
	return err
}

// GetMayastorPluginCmd return an exec cmd object setup to invoke the plugin
// for the mayastor IOEngine
func GetMayastorPluginCmd(arg ...string) *exec.Cmd {
	binPath := GetPluginPath()
	//	if e2e_config.GetConfig().Product.KubectlPluginName != "kubectl-mayastor" {
	var cmd *exec.Cmd
	if filepath.Base(binPath) != "kubectl-mayastor" {
		cmd = exec.Command(binPath, append([]string{"mayastor"}, arg...)...)
	} else {
		cmd = exec.Command(binPath, arg...)
	}
	// Detach from the controlling terminal so a confirmation prompt fails
	// fast (as in CI) instead of blocking on /dev/tty when run from screen/tmux.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd
}

// RunMayastorPluginCmd runs the plugin with the given args and returns stdout
// and stderr separately along with the process exit code. Unlike
// GetMayastorPluginCmd+CombinedOutput (which assumes a REST JSON error body),
// this is for BDD steps that assert on plugin-level usage/argument errors,
// e.g. "the command should fail with a usage error", where there is no JSON
// to unmarshal and stdout/stderr need to be inspected independently.
func RunMayastorPluginCmd(arg ...string) (stdout string, stderr string, exitCode int, err error) {
	cmd := GetMayastorPluginCmd(arg...)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf

	err = cmd.Run()
	exitCode = -1
	if cmd.ProcessState != nil {
		exitCode = cmd.ProcessState.ExitCode()
	}
	return outBuf.String(), errBuf.String(), exitCode, err
}

// GetPluginCmd return an exec cmd object
func GetPluginCmd(arg ...string) *exec.Cmd {
	binPath := GetPluginPath()
	return exec.Command(binPath, arg...)
}

// GetPluginName return the name of the plugin
func GetPluginName() string {
	binPath := GetPluginPath()
	if filepath.Base(binPath) == e2e_config.GetConfig().Product.KubectlPluginName {
		return e2e_config.GetConfig().Product.KubectlPluginName
	}
	return e2e_config.GetConfig().Product.KubectlOpenebsPluginName
}

// GetOpenebsPluginCmd returns an exec.Cmd for the kubectl-openebs plugin, regardless of config
func GetOpenebsPluginCmd(arg ...string) *exec.Cmd {
	binPath := e2e_config.GetConfig().Product.KubectlOpenebsPluginName
	return exec.Command(binPath, arg...)
}
