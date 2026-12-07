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

// Package runtimeparams holds the lists of environment variables which are
// propagated to controlled tasks on the CONFIGURE and START_ACTIVITY transitions.
// The lists are shared by AliECS-controlled tasks (core/environment, core/task)
// and ODC-controlled tasks (core/integration/odc). The lists contain only the
// variable names; any control-system-specific handling (renaming, formatting,
// duplicated key notation) is done by the respective consumer.
package runtimeparams

import "slices"

// StartActivityMandatory lists variables expected to be present at START_ACTIVITY.
// A missing mandatory variable is reported by the consumer, but does not fail the transition.
var StartActivityMandatory = []string{}

// StartActivityOptional lists variables which are propagated at START_ACTIVITY if present.
var StartActivityOptional = []string{
	"fill_info_fill_number",
	"fill_info_filling_scheme",
	"fill_info_beam_type",
	"fill_info_stable_beams_start_ms",
	"fill_info_stable_beams_end_ms",
	"run_number",
	"run_type",
	"run_start_time_ms",
	"run_end_time_ms", // included to ensure that a cleared SOEOR timestamp is propagated to all tasks during START-STOP-START
	"lhc_period",
	"pdp_beam_type",
	"pdp_override_run_start_time",
	"original_run_number",
}

// ConfigureMandatory lists variables expected to be present at CONFIGURE.
// A missing mandatory variable is reported by the consumer, but does not fail the transition.
var ConfigureMandatory = []string{
	"run_type",
	"lhc_period",
	"detectors",
}

// ConfigureOptional lists variables which are propagated at CONFIGURE if present.
var ConfigureOptional = []string{
	"pdp_beam_type",
	"pdp_force_run_as_raw",
	"pdp_override_run_start_time",
}

// StartActivityKeys returns all variable names propagated at START_ACTIVITY.
func StartActivityKeys() []string {
	return slices.Concat(StartActivityMandatory, StartActivityOptional)
}

// ConfigureKeys returns all variable names propagated at CONFIGURE.
func ConfigureKeys() []string {
	return slices.Concat(ConfigureMandatory, ConfigureOptional)
}

// MissingMandatory returns those of the mandatory keys which are absent from varStack.
func MissingMandatory(varStack map[string]string, mandatory []string) (missing []string) {
	for _, key := range mandatory {
		if _, ok := varStack[key]; !ok {
			missing = append(missing, key)
		}
	}
	return
}
