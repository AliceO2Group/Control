# ECS with Kubernetes

> ⚠️ **Warning**
> All Kubernetes work done is in a stage of prototype.

## Kubernetes Cluster

While prototyping we used many Kubernetes clusters, namely [`kind`](https://kind.sigs.k8s.io/), [`minikube`](https://minikube.sigs.k8s.io/docs/) and [`k3s`](https://k3s.io/)
in both local and remote cluster deployment. We used Openstack for remote deployment.
Follow the guides at the individual distributions in order to create the desired cluster setup.
k3s is recommended to run this prototype, as it is lightweight and easily installed distribution 
which is also [`CNCF`](https://www.cncf.io/training/certification/) certified. However kubernetes 
operator patterns used in this repo should be k8s distribution agnostic.

All settings of `k3s` were used as default except one: locked-in-memory size. Use `ulimit -l` to learn
what is the limit for the current user and `LimitMEMLOCK` inside the k3s systemd service config
to set it for correct value. Right now the `flp` user should have unlimited size (`LimitMEMLOCK=infinity`).
This config is necessary because even if you are running Pods with the privileged security context
under user flp, Kubernetes still sets limits according to its internal settings and doesn't
respect linux settings.

Another setup we expect at this moment to be present at the target nodes
is ability to run Pods with privileged permissions and also under user `flp`.
This means that the machine has to have `flp` user setup the same way as
if you would do the installation with [`o2-flp-setup`](https://alice-flp.docs.cern.ch/Operations/Experts/system-configuration/utils/o2-flp-setup/).

## Operator pattern

Any communication between kubernetes and OCC tasks and ECS and kubernetes is based on [operator pattern](https://kubernetes.io/docs/concepts/extend-kubernetes/operator/).
All operator pattern code implemented and expected to be used and deployed by ECS is located in the folder `control-operator`
with [README.md](/control-operator/README.md). 

> ⚠️ **Important** 
> `control-operator/README.md` contains usefull commands how to build/test/deploy operator pattern code with included Makefile.

## Direct ECS <-> Kubernetes bridge

Apart from the old way of deploying tasks via Apache Mesos ECS now supports deployment of tasks 
directly to the Kubernetes as well and it is up to Admin/User to decide where the task should run. 
In order for Task to be deployed in Kubernetes cluster we need to have environment and task managers 
running inside the cluster as these are responsible for managing Custom Resource Definitions of Task and Environment.

The bridge works as following:

1. **ECS core** (running outside the cluster) uses a typed Kubernetes client (`control-operator/pkg/client`) backed by `controller-runtime` to interact with the cluster.
2. When ECS deploys a task whose control mode is `kubernetes_direct` or `kubernetes_fairmq`, it creates a **custom Task object** and, if needed, an **custom Environment object** in the cluster instead of submitting a Mesos offer.
3. Inside the cluster, the **task-manager** and **environment-manager** operators (see `control-operator/cmd/`) watch these custom objects and reconcile the desired state — scheduling Pods, driving OCC gRPC state transitions, and writing status back into the custom object.
4. ECS watches the custom objectss via the Kubernetes Watch API and reacts to status changes exactly as it would to Mesos task updates, keeping the rest of the ECS state machine intact.

This design lets ECS reuse its existing environment lifecycle, configuration generation, and monitoring logic while outsourcing Pod scheduling and OCC communication to the in-cluster operators. The relevant code can be found in `task/manager.go` and `task/managerk8s.go`. 
The manager.go implements the split between Mesos and K8s tasks while managerk8s.go implements actual creation, deployment, transitioning and updating ECS structure. 

To deploy a Kubernetes task you can reuse existing control-workflow task YAML manifests, either by switching the whole environment to Kubernetes (see below) or by changing the control mode of a task class to `kubernetes_direct` or `kubernetes_fairmq`.

### Switching between Mesos and Kubernetes

Whether tasks run via Mesos or Kubernetes is controlled by a single variable, `run_tasks_with_kubernetes`. It requires `enableKubernetes` in core, otherwise the environment fails to be created. Neither the workflow templates nor the task classes need to change. When `run_tasks_with_kubernetes` is `true`, a role with `load: readout` behaves as follows, depending on the control mode in `tasks/readout.yaml`:
* `direct` or `fairmq`: the role loads the virtual task class `readout-k8s`. It is read from the same file `tasks/readout.yaml`, with its control mode switched to `kubernetes_direct` or `kubernetes_fairmq`. No `readout-k8s.yaml` file is needed or read. Because the virtual class has its own name, environments running `readout` via Mesos at the same time are not affected. The task is deployed with the TaskTemplate named after the original class, `readout`.
* `kubernetes_*` or `kubectl_*`: nothing changes, as the task class runs on Kubernetes already.
* `basic` or `hook`: the role is skipped, because such tasks cannot run on Kubernetes yet. An informational message is logged.

ECS passes `command.value`, `command.arguments` and `command.shell` to the operator through the `command`, `argsCLI` and `shell` fields of the `TaskReference` in the custom Environment object. The operator then runs the task the same way the Mesos executor does:
* `shell: true`: `command` (or the TaskTemplate container command, if `command` is empty), the TaskTemplate container args and `argsCLI` are joined with spaces into one script. That script runs as `/usr/bin/dumb-init /bin/sh -c '<script>'`, so quoting, `&&` chains and `$VAR` expansion behave as with Mesos. `dumb-init` runs as PID 1 and forwards signals to the task, so it has to be present in the task image.
* `shell: false`: `command`, if not empty, replaces the TaskTemplate container command, and `argsCLI` are appended to the container args as they are, with no shell processing.

Note that Kubernetes itself expands `$(VAR)` in container args when `VAR` is a container env var, also inside shell scripts. Write `$$(...)` to pass the literal text to the shell.

### Core configuration

The Kubernetes client in ECS core is configured with the following parameters, passed as CLI arguments or in placed in `o2/components/aliecs/ANY/any/settings` consul file:
| Parameter          | Default                     | Description |
|--------------------|-----------------------------|-------------|
| `enableKubernetes` | `false`                     | Turns on Kubernetes support in core. When disabled, the other parameters are ignored and core runs with Mesos only. |
| `kubeNamespace`    | `alice-tasks`               | Namespace in which ECS creates custom Task and Environment objects. Must not be empty when `enableKubernetes` is set. |
| `kubeConfig`       | `/home/aliecs/.kube/config` | Path to the kubeconfig used to access the cluster. If empty, core tries to use the in-cluster config, which works only when core itself runs inside the cluster. |

### TaskTemplates

Since some tasks are deployed with known values ahead of time (image, env vars, ...), we added the `TaskTemplate` CR, which stores this data in the cluster so the user doesn't have to define everything every time. You can find all the `TaskTemplate`s in the `ecs-manifests/task-templates` folder. Currently we have templates for DPL, Readout, and StfBuilder/Sender. These templates must be applied to the cluster for the ECS bridge to work.

### Clusters without Mesos agents

ECS can run workflows purely on Kubernetes, e.g. in the Kubernetes lab (see the `kubernetes` role in `system-configuration`), where only a Mesos master runs on the head node, without any Mesos agents. However, all tasks of such workflow have to be deployed to Kubernetes. If any enabled task is still deployed via Mesos (its control mode is not `kubernetes_direct` or `kubernetes_fairmq`), the deployment of the whole environment gets stuck, and so do all following deployments until core is restarted (see [OCTRL-1117](https://its.cern.ch/jira/browse/OCTRL-1117)).

Even simple Readout and Data Distribution workflows (`readout-dataflow`) run FairMQ shared memory cleanup tasks (`fairmq-shmcleanup` using `shell-command` and `fairmq-shmmonitor`), which are not containerised yet. With `run_tasks_with_kubernetes` set, roles whose task classes use the `basic` or `hook` control mode are skipped automatically.

## Running tasks (`KubectlTask`)

This method is obsoleted by direct ECS <-> Kubernetes bridge. However it should still work
for debugging purposes. It is maintained on a best-effort basis only.

To use KubectlTasks you need to have Task controller running in k8s cluster. 
You can find the details about the usage in the [documentation](/control-operator/README.md).

ECS is setup to run tasks through Mesos on all required hosts baremetal with active
task management (see [`ControllableTask`](/executor/executable/controllabletask.go))
and OCC gRPC communication. When running docker task through ECS we could easily
wrap command to be run into the docker container with proper settings
([see](/docs/running_docker.md)). This is however not possible for Kubernetes
workloads as the Pods are "hidden" inside the cluster. So we plan
to deploy our own Task Controller which will connect to and guide
OCC state machine of required tasks. Thus we need to create custom
POC way to communicate with Kubernetes cluster from Mesos executor.

The reason why we don't call Kubernetes cluster directly from ECS core
is that ECS does a lot of heavy lifting while deploying workloads,
monitoring workloads and by generating a lot of configuration which
is not trivial to replicate manually. However, if we create some class
that would be able to deploy one task into the Kubernetes and monitor its
state we could replicate `ControllableTask` workflow and leave ECS
mostly intact for now, save a lot of work and focus on prototyping
Kubernetes operator pattern.

Thus [`KubectlTask`](/executor/executable/kubectltask.go) was created. This class
is written as a wrapper around `kubectl` utility to manage Kubernetes cluster.
It is based on following `kubectl` commands:

* `apply` => `kubectl apply -f manifest.yaml` - deploys resource described inside given manifest
* `delete` => `kubectl delete -f manifest.yaml` - deletes resource from cluster
* `patch` => `kubectl patch -f exampletask.yaml --type='json' -p='[{"op": "replace", "path": "/spec/state", "value": "running"}]` - changes the state of resource inside cluster
* `get` => `kubectl get -f manifest.yaml -o jsonpath='{.spec.state}'` - queries exact field of resource (`state` in the example) inside cluster.

These four commands allow us to deploy and monitor status of the deployed
resource without necessity to interact with it directly. However `KubectlTask`
expects that resource is the [Task](/control-operator/api/v1alpha1/task_types.go).

In order to activate `KubectlTask` you need to change yaml template
inside the `ControlWorkflows` directory. Namely:

* add path to the kubectl manifest as the first argument in `.command.arguments` field
* change `.control.mode` to either `kubectl_direct` or `kubectl_fairmq`
You can find working template inside `control-operator/ecs-manifests/control-workflows/*-kube.yaml`

Working kubectl manifests are to be found in `control-operator/ecs-manifests/kubernetes-manifests`.
You can see `*test.yaml` for concrete deployable manifests by `kubectl apply`, the rest
are the templates with variables to be filled in in a `${var}` format. `KubectlTask`
fills these variables from env vars.
