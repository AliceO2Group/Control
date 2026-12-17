/*
 * === This file is part of ALICE O² ===
 *
 * Copyright 2026 CERN and copyright holders of ALICE O².
 * Author: Michal Tichak <michal.tichak@cern.ch>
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

package controller

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	v1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	aliecsv1alpha1 "github.com/AliceO2Group/Control/control-operator/api/v1alpha1"
	"github.com/go-logr/logr"
)

// EnvironmentReconciler reconciles a Environment object
type EnvironmentReconciler struct {
	client.Client
	Scheme *runtime.Scheme
	// ShellLauncher is the container command used for tasks referenced with shell: true,
	// the script is passed as its single argument. Defaults to DefaultTaskLauncher.
	ShellLauncher []string
}

// DefaultTaskLauncher runs the task script through a shell. dumb-init runs as PID 1 and forwards
// signals to the whole process group, so they reach the actual task and not only the shell.
var DefaultTaskLauncher = []string{"/usr/bin/dumb-init", "/bin/sh", "-c"}

func (r *EnvironmentReconciler) shellLauncher() []string {
	if len(r.ShellLauncher) > 0 {
		return r.ShellLauncher
	}
	return DefaultTaskLauncher
}

func (r *EnvironmentReconciler) runTasksFromReferenceOnNode(ctx context.Context, taskReferences []aliecsv1alpha1.TaskReference,
	nodename string, resolvedNodename string, req ctrl.Request, environment *aliecsv1alpha1.Environment, log logr.Logger,
) (*ctrl.Result, error) {
	for _, taskReference := range taskReferences {

		log.Info("getting stored template for task", "task", taskReference.Name)
		taskTemplateName := taskReference.Name
		if strings.HasPrefix(taskTemplateName, "jit-") {
			log.Info("getting dpl TaskTemplate for task", "task", taskReference.Name)
			taskTemplateName = "dpl"
		}
		template := &aliecsv1alpha1.TaskTemplate{}
		if err := r.Get(ctx, types.NamespacedName{Namespace: req.Namespace, Name: taskTemplateName}, template); err != nil {
			log.Error(err, "failed to get template for task", "task", taskReference.Name)
			return &ctrl.Result{}, nil
		}

		task := &aliecsv1alpha1.Task{}
		task.Namespace = req.Namespace
		task.Name = fmt.Sprintf("%s-%s", nodename, template.Name)
		if taskReference.NameSuffix != "" {
			task.Name = fmt.Sprintf("%s-%s", task.Name, taskReference.NameSuffix)
		}
		task.Name = strings.ToLower(task.Name)

		if err := r.Get(ctx, types.NamespacedName{Name: task.Name, Namespace: task.Namespace}, task); err == nil {
			continue
		}

		// TODO: N^2 change
		for _, env := range template.Spec.EnvVars {
			if !slices.ContainsFunc(taskReference.Env, func(envVar v1.EnvVar) bool {
				return envVar.Name == env
			}) {
				log.Error(fmt.Errorf("didn't find required env: %s", env), "failed to fill in env vars from template")
				return &reconcile.Result{}, nil
			}
		}

		task.Spec.Pod = *template.Spec.Pod.DeepCopy()
		task.Spec.Control = *template.Spec.Control.DeepCopy()

		if task.Spec.Arguments == nil {
			task.Spec.Arguments = make(map[string]string)
		}

		if len(task.Spec.Pod.Containers) == 0 {
			log.Error(fmt.Errorf("template %s has no containers", template.Name), "failed to create task", "task", taskReference.Name)
			return &reconcile.Result{}, nil
		}
		handleEnvVars(task, taskReference)
		if err := buildContainerCommand(&task.Spec.Pod.Containers[0], taskReference, r.shellLauncher()); err != nil {
			log.Error(err, "failed to build container command", "task", taskReference.Name)
			return &reconcile.Result{}, nil
		}
		maps.Copy(task.Spec.Arguments, taskReference.ArgsTransition)

		task.Spec.Pod.NodeName = resolvedNodename
		task.Spec.NodeName = resolvedNodename
		task.Spec.State = environment.Spec.State

		task.Labels = labels(environment, nodename)
		if taskReference.TaskID != "" {
			task.Labels["taskID"] = taskReference.TaskID
		}

		if err := controllerutil.SetControllerReference(environment, task, r.Scheme); err != nil {
			log.Error(err, "failed to set controller reference", "task", task.Name)
			return &ctrl.Result{}, err
		}

		if err := r.Create(ctx, task); err != nil {
			if err = client.IgnoreAlreadyExists(err); err != nil {
				log.Error(err, "Failed to create task on node", "nodename", nodename, "task", task.Name)
				return &ctrl.Result{}, err
				// TODO: add error handling
			}
		}
	}
	return nil, nil
}

func handleEnvVars(task *aliecsv1alpha1.Task, taskReference aliecsv1alpha1.TaskReference) {
	// TODO: adapt for Pods with multiple containers
	// reference to existing Env Vars to overwrite them if found in taskReference
	existing := make(map[string]int, len(task.Spec.Pod.Containers[0].Env))
	for i, e := range task.Spec.Pod.Containers[0].Env {
		existing[e.Name] = i
	}
	for _, e := range taskReference.Env {
		if i, ok := existing[e.Name]; ok {
			task.Spec.Pod.Containers[0].Env[i] = e
		} else {
			task.Spec.Pod.Containers[0].Env = append(task.Spec.Pod.Containers[0].Env, e)
		}
	}

	// TODO: should the OCC_CONTROL_PORT handled in task_controller.go and set only Ports and types in this controller?
	for _, envVar := range task.Spec.Pod.Containers[0].Env {
		if envVar.Name == "OCC_CONTROL_PORT" {
			if port, err := strconv.Atoi(envVar.Value); err == nil {
				task.Spec.Control.Port = port
			}
			break
		}
	}
}

// buildContainerCommand sets the command and args of the task container according to the task reference.
// Without shell, Command (if given) replaces the template command and ArgsCLI are appended to the template args.
// With shell, Command (or the template command), the template args and ArgsCLI are joined with spaces into
// a single script, run by launcher, mirroring how the Mesos executor treats CommandInfo.shell.
func buildContainerCommand(c *v1.Container, ref aliecsv1alpha1.TaskReference, launcher []string) error {
	if !ref.Shell {
		if ref.Command != "" {
			c.Command = []string{ref.Command}
		}
		c.Args = append(c.Args, ref.ArgsCLI...)
		return nil
	}

	if len(launcher) == 0 {
		return fmt.Errorf("no shell launcher configured")
	}
	exe := ref.Command
	if exe == "" {
		exe = strings.Join(c.Command, " ")
	}
	parts := make([]string, 0, 1+len(c.Args)+len(ref.ArgsCLI))
	for _, part := range append(append([]string{exe}, c.Args...), ref.ArgsCLI...) {
		if strings.TrimSpace(part) != "" {
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		return fmt.Errorf("shell requested for task %s, but there is no command to run", ref.Name)
	}
	c.Command = slices.Clone(launcher)
	c.Args = []string{strings.Join(parts, " ")}
	return nil
}

func (r *EnvironmentReconciler) runTaskFromDefinitionOnNode(ctx context.Context, taskDefs []aliecsv1alpha1.TaskDefinition,
	nodename string, resolvedNodename string, req ctrl.Request, environment *aliecsv1alpha1.Environment, log logr.Logger,
) (*ctrl.Result, error) {
	for _, taskDef := range taskDefs {
		task := &aliecsv1alpha1.Task{}
		task.Namespace = req.Namespace
		task.Name = fmt.Sprintf("%s-%s", nodename, taskDef.Name)
		if err := r.Get(ctx, types.NamespacedName{Name: task.Name, Namespace: task.Namespace}, task); err == nil {
			continue
		}

		task.Spec.Pod = *taskDef.Spec.Pod.DeepCopy()
		task.Spec.Control = *taskDef.Spec.Control.DeepCopy()

		if len(taskDef.Spec.Arguments) > 0 {
			if task.Spec.Arguments == nil {
				task.Spec.Arguments = make(map[string]string)
			}
			maps.Copy(task.Spec.Arguments, taskDef.Spec.Arguments)
		}

		task.Spec.Pod.NodeName = resolvedNodename
		task.Spec.NodeName = resolvedNodename
		task.Spec.State = environment.Spec.State

		task.Labels = labels(environment, nodename)

		if err := controllerutil.SetControllerReference(environment, task, r.Scheme); err != nil {
			log.Error(err, "failed to set controller reference", "task", task.Name)
			return &ctrl.Result{}, err
		}

		if err := r.Create(ctx, task); err != nil {
			if err = client.IgnoreAlreadyExists(err); err != nil {
				log.Error(err, "Failed to create task on node", "nodename", nodename, "task", task.Name)
				return &ctrl.Result{}, err
				// TODO: add error handling
			}
		}

	}

	return nil, nil
}

// create label to bunch tasks to the environment and node
func labels(environment *aliecsv1alpha1.Environment, nodename string) map[string]string {
	return map[string]string{
		"environment": environment.Name,
		"node":        nodename,
	}
}

const environmentFinalizer = "aliecs.alice.cern/environment-finalizer"

// +kubebuilder:rbac:groups=aliecs.alice.cern,resources=environments,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=aliecs.alice.cern,resources=environments/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=aliecs.alice.cern,resources=environments/finalizers,verbs=update
// +kubebuilder:rbac:groups=aliecs.alice.cern,resources=tasktemplates,verbs=get;list;watch
// +kubebuilder:rbac:groups=core,resources=nodes,verbs=get;list;watch

// Reconcile is part of the main kubernetes reconciliation loop which aims to
// move the current state of the cluster closer to the desired state.
// TODO(user): Modify the Reconcile function to compare the state specified by
// the Environment object against the actual cluster state, and then
// perform operations to make the cluster state reflect the state specified by
// the user.
//
// For more details, check Reconcile and its Result here:
// - https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.23.1/pkg/reconcile
func (r *EnvironmentReconciler) handleFinalizer(ctx context.Context, environment *aliecsv1alpha1.Environment, log logr.Logger) (ctrl.Result, bool, error) {
	if environment.DeletionTimestamp.IsZero() {
		if controllerutil.ContainsFinalizer(environment, environmentFinalizer) {
			// finalizer already in place, nothing to do: continue reconciliation
			return ctrl.Result{}, false, nil
		}
		controllerutil.AddFinalizer(environment, environmentFinalizer)
		return ctrl.Result{}, true, r.Update(ctx, environment)
	}

	// environment is being deleted
	if !controllerutil.ContainsFinalizer(environment, environmentFinalizer) {
		return ctrl.Result{}, true, nil
	}

	tasks := &aliecsv1alpha1.TaskList{}
	if err := r.List(ctx, tasks, client.InNamespace(environment.Namespace), client.MatchingLabels{"environment": environment.Name}); err != nil {
		return ctrl.Result{}, true, err
	}

	if len(tasks.Items) > 0 {
		for i := range tasks.Items {
			if !tasks.Items[i].DeletionTimestamp.IsZero() {
				continue
			}
			if err := r.Delete(ctx, &tasks.Items[i]); err != nil && !k8serrors.IsNotFound(err) {
				return ctrl.Result{}, true, err
			}
		}
		log.Info("waiting for tasks to be deleted before removing environment", "remaining", len(tasks.Items))
		return ctrl.Result{}, true, nil
	}

	controllerutil.RemoveFinalizer(environment, environmentFinalizer)
	return ctrl.Result{}, true, r.Update(ctx, environment)
}

func (r *EnvironmentReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	environment := &aliecsv1alpha1.Environment{}
	if err := r.Get(ctx, req.NamespacedName, environment); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	if res, stop, err := r.handleFinalizer(ctx, environment, log); err != nil || stop {
		return res, err
	}

	if environment.Status.State == "" {
		nodeNames, err := r.listAndParseNodes(ctx)
		if err != nil {
			return ctrl.Result{}, err
		}

		for nodename, tasksReferences := range environment.TaskTemplates.Tasks {
			log.Info("creating tasks for hostname from references", "hostname", nodename, "number of tasks", len(tasksReferences))
			resolvedName, err := resolveNodeName(nodeNames, nodename)
			if err != nil {
				return ctrl.Result{}, err
			}

			if res, err := r.runTasksFromReferenceOnNode(ctx, tasksReferences, nodename, resolvedName, req, environment, log); res != nil {
				return *res, err
			}
		}

		for nodename, taskTemplates := range environment.Spec.Tasks {
			log.Info("creating tasks for hostname from definitions", "hostname", nodename, "number of tasks", len(taskTemplates))
			resolvedName, err := resolveNodeName(nodeNames, nodename)
			if err != nil {
				return ctrl.Result{}, err
			}

			if res, err := r.runTaskFromDefinitionOnNode(ctx, taskTemplates, nodename, resolvedName, req, environment, log); res != nil {
				return *res, err
			}
		}
	}

	tasks := &aliecsv1alpha1.TaskList{}
	if err := r.List(ctx, tasks, client.InNamespace(environment.Namespace), client.MatchingLabels{"environment": environment.Name}); err != nil {
		log.Error(err, "failed to get list of tasks for this environment")
		return ctrl.Result{}, err
	}

	if environment.Status.Tasks == nil {
		environment.Status.Tasks = make(map[string]map[string]string)
	}

	for _, task := range tasks.Items {
		nodename := task.Spec.Pod.NodeName
		if environment.Status.Tasks[nodename] == nil {
			environment.Status.Tasks[nodename] = make(map[string]string)
		}

		environment.Status.Tasks[nodename][task.Name] = task.Status.State
	}

	environment.Status.State = aggregateState(tasks.Items, environment.Status.State)

	for _, task := range tasks.Items {
		if task.Spec.State != environment.Spec.State {
			patch := client.MergeFrom(task.DeepCopy())
			task.Spec.State = environment.Spec.State
			if err := r.Patch(ctx, &task, patch); err != nil {
				log.Error(err, "failed to patch task state", "task", task.Name)
			}
		}
	}

	if err := r.Status().Update(ctx, environment); err != nil {
		if k8serrors.IsConflict(err) {
			return ctrl.Result{Requeue: true}, nil
		}
		log.Error(err, "failed to update status")
		return ctrl.Result{}, err
	}

	return ctrl.Result{}, nil
}

var filterList = []string{"cern", "ch"}

// listAndParseNodes asks k8s cluster for all nodes and it creates map out of them containing the node names
// and also partial node names while filtering those from `filterList`, so map will contain following for example:
// { "flp001.cern.ch": "flp001.cern.ch", "flp001": "flp001.cern.ch" }
func (r *EnvironmentReconciler) listAndParseNodes(ctx context.Context) (map[string]string, error) {
	nodeList := &v1.NodeList{}
	nodeNames := make(map[string]string)
	if err := r.List(ctx, nodeList); err != nil {
		return nodeNames, fmt.Errorf("listing nodes: %w", err)
	}

	for _, node := range nodeList.Items {
		if val, ok := nodeNames[node.Name]; ok {
			return nil, fmt.Errorf("duplicate node names %s and %s ", node.Name, val)
		}
		nodeNames[node.Name] = node.Name
		for _, nodePart := range strings.Split(node.Name, ".") {
			if !slices.Contains(filterList, nodePart) {
				if val, ok := nodeNames[nodePart]; ok {
					return nil, fmt.Errorf("duplicate partial node names %s and %s ", nodePart, val)
				}
				nodeNames[nodePart] = node.Name
			}
		}
	}

	return nodeNames, nil
}

// resolveNodeNames checks created map in listAndParseNodes for any match
func resolveNodeName(nodes map[string]string, nodename string) (string, error) {
	if res, ok := nodes[nodename]; !ok {
		return "", fmt.Errorf("node not in cluster: %s", nodename)
	} else {
		return res, nil
	}
}

func aggregateState(tasks []aliecsv1alpha1.Task, previousState string) string {
	if len(tasks) == 0 {
		return previousState
	}

	first := tasks[0].Status.State
	allSame := true
	for _, task := range tasks {
		if task.Status.State == "error" {
			return "error"
		}
		if task.Status.State != first {
			allSame = false
		}
	}

	if allSame {
		return first
	}
	return previousState
}

// SetupWithManager sets up the controller with the Manager.
func (r *EnvironmentReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&aliecsv1alpha1.Environment{}).
		Owns(&aliecsv1alpha1.Task{}).
		Watches(&aliecsv1alpha1.TaskTemplate{}, handler.EnqueueRequestsFromMapFunc(func(ctx context.Context, obj client.Object) []reconcile.Request {
			return nil
		})).
		Named("environment").
		Complete(r)
}
