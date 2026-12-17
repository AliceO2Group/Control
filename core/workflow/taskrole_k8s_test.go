package workflow

import (
	"os"
	"path/filepath"

	"github.com/AliceO2Group/Control/common/gera"
	"github.com/AliceO2Group/Control/core/repos"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/viper"
)

var _ = Describe("task role with run_tasks_with_kubernetes", func() {
	var repo repos.Repo

	newTaskRole := func(load string, vars map[string]string) *taskRole {
		return &taskRole{
			roleBase: roleBase{
				Name:     "task1",
				Enabled:  "true",
				Defaults: gera.MakeMap[string, string](),
				Vars:     gera.MakeMapWithMap(vars),
				UserVars: gera.MakeMap[string, string](),
			},
			LoadTaskClass: load,
		}
	}

	BeforeEach(func() {
		reposPath := GinkgoT().TempDir()
		_, repo, _ = repos.NewRepo("/home/user/git/ControlWorkflows", "", reposPath)
		repo.Hash = "abc"
		tasksDir := filepath.Join(reposPath, repo.GetIdentifier(), "tasks")
		Expect(os.MkdirAll(tasksDir, 0o755)).To(Succeed())
		for name, mode := range map[string]string{
			"readout":     "direct",
			"stfsender":   "fairmq",
			"shmcleanup":  "basic",
			"already-k8s": "kubernetes_fairmq",
		} {
			Expect(os.WriteFile(filepath.Join(tasksDir, name+".yaml"),
				[]byte("name: "+name+"\ncontrol:\n  mode: "+mode+"\n"), 0o644)).To(Succeed())
		}
		viper.Set("enableKubernetes", true)
		DeferCleanup(func() { viper.Set("enableKubernetes", false) })
	})

	on := map[string]string{"run_tasks_with_kubernetes": "true"}
	tasksPrefix := func() string { return repo.GetIdentifier() + "/tasks/" }

	It("keeps the original task class when the switch is off", func() {
		t := newTaskRole("readout", map[string]string{"run_tasks_with_kubernetes": "false"})
		Expect(t.resolveTaskClassIdentifier(&repo)).To(Succeed())
		Expect(t.LoadTaskClass).To(Equal(tasksPrefix() + "readout@abc"))
	})

	It("loads the virtual -k8s task class for direct and fairmq task classes", func() {
		for _, name := range []string{"readout", "stfsender"} {
			t := newTaskRole(name, on)
			Expect(t.resolveTaskClassIdentifier(&repo)).To(Succeed())
			Expect(t.LoadTaskClass).To(Equal(tasksPrefix() + name + "-k8s@abc"))
			Expect(t.IsEnabled()).To(BeTrue())
		}
	})

	It("disables roles of basic task classes", func() {
		t := newTaskRole("shmcleanup", on)
		Expect(t.resolveTaskClassIdentifier(&repo)).To(Succeed())
		Expect(t.IsEnabled()).To(BeFalse())
	})

	It("keeps task classes which run on Kubernetes already", func() {
		t := newTaskRole("already-k8s", on)
		Expect(t.resolveTaskClassIdentifier(&repo)).To(Succeed())
		Expect(t.LoadTaskClass).To(Equal(tasksPrefix() + "already-k8s@abc"))
	})

	It("does not touch JIT task classes generated for Kubernetes", func() {
		t := newTaskRole("jit-k8s-0123-dev", on)
		Expect(t.resolveTaskClassIdentifier(&repo)).To(Succeed())
		Expect(t.LoadTaskClass).To(Equal(tasksPrefix() + "jit-k8s-0123-dev@abc"))
	})

	It("fails for a missing task class file", func() {
		t := newTaskRole("missing", on)
		Expect(t.resolveTaskClassIdentifier(&repo)).NotTo(Succeed())
	})

	It("fails when Kubernetes is not enabled in core", func() {
		viper.Set("enableKubernetes", false)
		t := newTaskRole("readout", on)
		Expect(t.resolveTaskClassIdentifier(&repo)).NotTo(Succeed())
	})
})
