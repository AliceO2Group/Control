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

package runtimeparams

import (
	"reflect"
	"testing"
)

func TestMissingMandatory(t *testing.T) {
	got := MissingMandatory(map[string]string{"a": "1", "c": ""}, []string{"a", "b", "c", "d"})
	if want := []string{"b", "d"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := MissingMandatory(nil, nil); len(got) != 0 {
		t.Errorf("expected nothing missing, got %v", got)
	}
}

func TestKeysNoDuplicates(t *testing.T) {
	for _, keys := range [][]string{StartActivityKeys(), ConfigureKeys()} {
		seen := map[string]bool{}
		for _, k := range keys {
			if seen[k] {
				t.Errorf("duplicate key %s", k)
			}
			seen[k] = true
		}
	}
}
