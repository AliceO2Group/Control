package controlmode

import "testing"

func TestToKubernetes(t *testing.T) {
	for in, want := range map[ControlMode]ControlMode{
		DIRECT:            KUBERNETES_DIRECT,
		FAIRMQ:            KUBERNETES_FAIRMQ,
		BASIC:             BASIC,
		HOOK:              HOOK,
		KUBECTL_DIRECT:    KUBECTL_DIRECT,
		KUBECTL_FAIRMQ:    KUBECTL_FAIRMQ,
		KUBERNETES_DIRECT: KUBERNETES_DIRECT,
		KUBERNETES_FAIRMQ: KUBERNETES_FAIRMQ,
	} {
		if got := in.ToKubernetes(); got != want {
			t.Errorf("%s.ToKubernetes() = %s, want %s", in, got, want)
		}
	}
}
