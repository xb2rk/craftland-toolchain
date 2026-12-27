// Package session orchestrates one compile from a pinned toolchain.Generation:
// parse -> bind -> lower -> emit/assembly -> validate -> manifest -> identity
// and proof. It reads inputs once from the Generation snapshot and produces a
// deterministic contract.Bundle.
package session
