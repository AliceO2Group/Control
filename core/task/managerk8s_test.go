/*
 * === This file is part of ALICE O² ===
 *
 * Copyright 2026 CERN and copyright holders of ALICE O².
 * Author: Piotr Konopka <piotr.jan.konopka@cern.ch>
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with this program.  If not, see <http://www.gnu.org/licenses/>.
 *
 * In applying this license CERN does not waive the privileges and
 * immunities granted to it by virtue of its status as an
 * Intergovernmental Organization or submit itself to any jurisdiction.
 */

package task

import (
	"slices"
	"testing"

	"github.com/AliceO2Group/Control/common"
)

func TestK8sTaskReferencePassesShellAndCommand(t *testing.T) {
	strPtr := func(s string) *string { return &s }
	boolPtr := func(b bool) *bool { return &b }

	for name, tc := range map[string]struct {
		cmd       common.CommandInfo
		wantShell bool
		wantCmd   string
		wantArgs  []string
	}{
		"shell task": {
			cmd: common.CommandInfo{
				Shell:     boolPtr(true),
				Value:     strPtr(" source /etc/profile.d/modules.sh && StfBuilder "),
				Arguments: []string{"--monitoring-backend='x'", " ", "--id"},
			},
			wantShell: true,
			wantCmd:   "source /etc/profile.d/modules.sh && StfBuilder",
			wantArgs:  []string{"--monitoring-backend='x'", "--id"},
		},
		"non-shell task": {
			cmd: common.CommandInfo{
				Value:     strPtr("/opt/o2/bin/o2-readout-exe"),
				Arguments: []string{"consul-ini://x", ""},
			},
			wantShell: false,
			wantCmd:   "/opt/o2/bin/o2-readout-exe",
			wantArgs:  []string{"consul-ini://x"},
		},
		"no value": {
			cmd:      common.CommandInfo{Arguments: []string{"--a"}},
			wantArgs: []string{"--a"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			cmd := &common.TaskCommandInfo{CommandInfo: tc.cmd}
			cmd.Env = []string{"O2_ROLE=flp001", "EMPTY="}
			ref := k8sTaskReference(cmd, "stfbuilder", "tid", "sfx")
			if ref.Shell != tc.wantShell || ref.Command != tc.wantCmd || !slices.Equal(ref.ArgsCLI, tc.wantArgs) {
				t.Errorf("got shell=%v command=%q args=%q", ref.Shell, ref.Command, ref.ArgsCLI)
			}
			if ref.Name != "stfbuilder" || ref.TaskID != "tid" || ref.NameSuffix != "sfx" || len(ref.Env) != 2 {
				t.Errorf("unexpected reference identity/env: %+v", ref)
			}
		})
	}
}

func TestK8sTaskClassVariant(t *testing.T) {
	for in, want := range map[string]struct {
		base  string
		isK8s bool
	}{
		"github.com/x/ControlWorkflows/tasks/readout-k8s":          {"github.com/x/ControlWorkflows/tasks/readout", true},
		"github.com/x/ControlWorkflows/tasks/readout":              {"github.com/x/ControlWorkflows/tasks/readout", false},
		"github.com/x/ControlWorkflows/tasks/-k8s":                 {"github.com/x/ControlWorkflows/tasks/-k8s", false},
		"github.com/x/ControlWorkflows/tasks/jit-k8s-0123-dev-k8s": {"github.com/x/ControlWorkflows/tasks/jit-k8s-0123-dev-k8s", false},
	} {
		base, isK8s := k8sTaskClassVariant(in)
		if base != want.base || isK8s != want.isK8s {
			t.Errorf("k8sTaskClassVariant(%q) = %q, %v; want %q, %v", in, base, isK8s, want.base, want.isK8s)
		}
	}
}
