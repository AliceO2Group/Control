/*
 * === This file is part of ALICE O² ===
 *
 * Copyright 2018 CERN and copyright holders of ALICE O².
 * Author: Teo Mrnjavac <teo.mrnjavac@cern.ch>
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

package environment

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/AliceO2Group/Control/common/logger/infologger"
	"github.com/AliceO2Group/Control/common/runtimeparams"
	"github.com/AliceO2Group/Control/core/controlcommands"
	"github.com/iancoleman/strcase"

	"github.com/AliceO2Group/Control/core/workflow"

	"github.com/AliceO2Group/Control/common/event"
	"github.com/AliceO2Group/Control/common/monitoring"
	"github.com/AliceO2Group/Control/core/task"
	"github.com/AliceO2Group/Control/core/task/taskop"
)

func NewConfigureTransition(taskman *task.Manager) Transition {
	return &ConfigureTransition{
		baseTransition: baseTransition{
			name:    "CONFIGURE",
			taskman: taskman,
		},
	}
}

type ConfigureTransition struct {
	baseTransition
}

func (t ConfigureTransition) do(env *Environment) (err error) {
	if env == nil {
		return errors.New("cannot transition in NIL environment")
	}

	metric := t.transitionDoMetric(env)
	defer monitoring.TimerSendSingle(&metric, monitoring.Millisecond)()

	wf := env.Workflow()

	activeTasks := workflow.GetActiveTasks(wf)

	if len(activeTasks) != 0 {
		// err = t.taskman.ConfigureTasks(env.Id().Array(), tasks)
		taskmanMessage := task.NewEnvironmentMessage(taskop.ConfigureTasks, env.Id(), activeTasks, nil)
		taskmanMessage.SetArguments(t.buildConfigureArgs(env))
		t.taskman.MessageChannel <- taskmanMessage
	}
	incomingEv := <-env.stateChangedCh
	// If some tasks failed to transition
	if tasksStateErrors := incomingEv.GetTasksStateChangedError(); tasksStateErrors != nil {
		metric.AddResult(monitoring.ERROR)
		return tasksStateErrors
	}

	env.sendEnvironmentEvent(&event.EnvironmentEvent{EnvironmentID: env.Id().String(), State: "CONFIGURED"})
	metric.AddResult(monitoring.SUCCESS)
	return
}

// buildConfigureArgs prepares the environment-wide arguments common to all AliECS-controlled tasks on CONFIGURE.
func (t ConfigureTransition) buildConfigureArgs(env *Environment) controlcommands.PropertyMap {
	args := make(controlcommands.PropertyMap)
	wf := env.Workflow()
	if wf == nil {
		return args
	}
	cvs, err := wf.ConsolidatedVarStack()
	if err != nil {
		log.WithError(err).
			WithField("partition", env.Id().String()).
			Warn("cannot acquire consolidated variable stack for CONFIGURE arguments")
		return args
	}

	if missing := runtimeparams.MissingMandatory(cvs, runtimeparams.ConfigureMandatory); len(missing) > 0 {
		log.WithField("partition", env.Id().String()).
			WithField("call", "CONFIGURE").
			WithField(infologger.Level, infologger.IL_Support).
			Warnf("could not get variables %s from environment context", strings.Join(missing, ", "))
	}

	set := func(key, value string) {
		args[strcase.ToLowerCamel(key)] = value
		args[key] = value
	}
	// We mimic how these variables are processed for ODC-controlled tasks for uniformity.
	// Ideally, we will converge to have the same code handle both.
	for _, key := range runtimeparams.ConfigureKeys() {
		value, ok := cvs[key]
		if !ok {
			continue
		}
		switch key {
		case "pdp_force_run_as_raw":
			set("force_run_as_raw", value)
		case "detectors":
			detectors := make([]string, 0)
			if err := json.Unmarshal([]byte(value), &detectors); err != nil {
				log.WithError(err).
					WithField("partition", env.Id().String()).
					WithField("call", "CONFIGURE").
					Warn("cannot parse general detector list")
				continue
			}
			slices.Sort(detectors)
			set(key, strings.Join(detectors, ","))
		case "pdp_override_run_start_time":
			// handled as orbit-reset-time in Task.BuildPropertyMap
		default:
			set(key, value)
		}
	}
	return args
}
