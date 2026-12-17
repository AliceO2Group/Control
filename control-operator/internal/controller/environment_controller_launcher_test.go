package controller

import (
	"slices"
	"testing"

	v1 "k8s.io/api/core/v1"

	aliecsv1alpha1 "github.com/AliceO2Group/Control/control-operator/api/v1alpha1"
)

func TestBuildContainerCommand(t *testing.T) {
	launcher := []string{"/usr/bin/dumb-init", "/bin/sh", "-c"}

	for name, tc := range map[string]struct {
		container   v1.Container
		ref         aliecsv1alpha1.TaskReference
		wantCommand []string
		wantArgs    []string
	}{
		"no shell, template command kept": {
			container:   v1.Container{Command: []string{"numactl"}, Args: []string{"--tmpl"}},
			ref:         aliecsv1alpha1.TaskReference{ArgsCLI: []string{"--a", "--b"}},
			wantCommand: []string{"numactl"},
			wantArgs:    []string{"--tmpl", "--a", "--b"},
		},
		"no shell, command overridden": {
			container:   v1.Container{Command: []string{"numactl"}},
			ref:         aliecsv1alpha1.TaskReference{Command: "/opt/o2/bin/o2-readout-exe", ArgsCLI: []string{"consul-ini://x"}},
			wantCommand: []string{"/opt/o2/bin/o2-readout-exe"},
			wantArgs:    []string{"consul-ini://x"},
		},
		"shell with command, quotes and chains kept verbatim": {
			// a stale command/args in the template must not end up in front of the script
			container: v1.Container{Command: []string{"old"}, Args: nil},
			ref: aliecsv1alpha1.TaskReference{
				Shell:   true,
				Command: "source /etc/profile.d/o2.sh && StfBuilder",
				ArgsCLI: []string{"--monitoring-backend='influxdb-unix:///tmp/telegraf.sock'", "|", "b"},
			},
			wantCommand: launcher,
			wantArgs:    []string{"source /etc/profile.d/o2.sh && StfBuilder --monitoring-backend='influxdb-unix:///tmp/telegraf.sock' | b"},
		},
		"shell falls back to template command and args": {
			container:   v1.Container{Command: []string{"numactl"}, Args: []string{"--cpunodebind=0"}},
			ref:         aliecsv1alpha1.TaskReference{Shell: true, ArgsCLI: []string{"--", "StfSender", " ", "--x=\"\""}},
			wantCommand: launcher,
			wantArgs:    []string{`numactl --cpunodebind=0 -- StfSender --x=""`},
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := tc.container
			if err := buildContainerCommand(&c, tc.ref, launcher); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !slices.Equal(c.Command, tc.wantCommand) {
				t.Errorf("command: got %q, want %q", c.Command, tc.wantCommand)
			}
			if !slices.Equal(c.Args, tc.wantArgs) {
				t.Errorf("args: got %q, want %q", c.Args, tc.wantArgs)
			}
		})
	}
}

func TestBuildContainerCommandDoesNotAliasLauncher(t *testing.T) {
	launcher := []string{"/bin/sh", "-c"}
	c := v1.Container{}
	if err := buildContainerCommand(&c, aliecsv1alpha1.TaskReference{Shell: true, Command: "true"}, launcher); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	c.Command[0] = "changed"
	if launcher[0] != "/bin/sh" {
		t.Error("container command must not share the launcher slice")
	}
}

func TestBuildContainerCommandRejectsInvalidInput(t *testing.T) {
	for name, tc := range map[string]struct {
		ref      aliecsv1alpha1.TaskReference
		launcher []string
	}{
		"shell with nothing to run": {aliecsv1alpha1.TaskReference{Name: "x", Shell: true, ArgsCLI: []string{" "}}, DefaultTaskLauncher},
		"shell without launcher":    {aliecsv1alpha1.TaskReference{Name: "x", Shell: true, Command: "a"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			c := v1.Container{}
			if err := buildContainerCommand(&c, tc.ref, tc.launcher); err == nil {
				t.Error("expected an error")
			}
		})
	}
}
