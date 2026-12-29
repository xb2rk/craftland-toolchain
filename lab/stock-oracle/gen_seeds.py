#!/usr/bin/env python
"""G1 seed generator (Phase 8): V1 testdata + lab fixtures -> seeds.json.

Every seed carries a mandatory grammarRef (GRAMMAR.md section). Duplicates by
content hash are flagged (run=false) instead of being silently dropped.
"""
import hashlib
import json
import pathlib

REPO = pathlib.Path(__file__).resolve().parents[2]
OUT = pathlib.Path(__file__).resolve().parent / "seeds.json"
PVZ_EDITOR = "pvz-pin"
CARRIER_EDITOR = "fixture:compiler/testdata/fixtures/carrier-identity/EditorGen"

CORPUS_REF = {
    "bindingeffects": "GRAMMAR §7.6/§8 (assignment/call effects)", "bodyir": "GRAMMAR §6/§7 (body IR)",
    "callaliases": "GRAMMAR §4.3/§8.4 (call alias)", "calleroperand": "GRAMMAR §8.4 (caller operand)",
    "callmodes": "GRAMMAR §7.4 (wait/start)", "casepaths": "GRAMMAR §3.3 (import path case)",
    "collections": "GRAMMAR §9.2/§10.1 (List/Map)", "collectionwrites": "GRAMMAR §7.6/§8.3 (indexed write)",
    "colorenum": "GRAMMAR §4.4/§10.1 colorV", "control": "GRAMMAR §7.7-§7.9 (if/for/while)",
    "controlconditions": "GRAMMAR §8.1 (conditions)", "declarationaliases": "GRAMMAR §4.3 (alias decl)",
    "declarationregistry": "GRAMMAR §4/§3.3 (declaration registry)", "declarationtypes": "GRAMMAR §9 (declaration types)",
    "dualevents": "GRAMMAR §4.8 (events)", "duplicateevent": "GRAMMAR §4.8 (duplicate event)",
    "editorresources": "GRAMMAR §3.3 + OB56 §3.1 (EditorGen)", "eventvisibility": "GRAMMAR §4.8 (event visibility)",
    "generation": "GRAMMAR §13 (generation)", "graphbody": "GRAMMAR §5 (graph body)",
    "initializers": "GRAMMAR §10 (initializers)", "instances": "GRAMMAR §5/§8.2 (instances)",
    "links": "GRAMMAR §3.3/§5 (graph links)", "localdefaults": "GRAMMAR §7.5 (local defaults)",
    "modern_assembly": "GRAMMAR §4 + OB56 §3.3 (assembly)", "multilinestring": "GRAMMAR §2.12 (strings)",
    "nilcast": "GRAMMAR §8.6/§10.2 (nil cast)", "outargs": "GRAMMAR §6.5/§11.8 (out args)",
    "propertyvalues": "GRAMMAR §5/§7.6 (property values)", "qualifiedevent": "GRAMMAR §4.8 (qualified event)",
    "tuplefields": "GRAMMAR §4.5 (tuple fields)", "typeofoperands": "GRAMMAR §8.5 (typeof)",
    "vectorexpr": "GRAMMAR §10.1 (vector literals)",
}
INVALID_REF = {
    "invalid": "GRAMMAR §13 (syntax reject)", "invalid-component-dup": "GRAMMAR §4.6 (component duplicate)",
    "invalid-declaration-nominal": "GRAMMAR §9 + OB56 V-01 (nominal reject)",
    "invalid-declaration-platform": "GRAMMAR §4.1 (platform reject)",
    "invalid-declaration-readonly": "GRAMMAR §4.1 (readonly reject)",
    "invalid-enum-assembly": "GRAMMAR §4.4 (enum assembly reject)",
    "invalid-event-conflict": "GRAMMAR §4.8 (event conflict)",
    "invalid-type-projection": "GRAMMAR §9 + OB56 §3.3 (type projection reject)",
}
CARRIER_REF = {
    "DifferentResource": "GRAMMAR §9.2 (generic identity)", "Sibling": "GRAMMAR §9.2 (generic identity)",
    "ScalarWidth": "GRAMMAR §9.2 (generic identity)", "DifferentEnum": "GRAMMAR §9.2 (generic identity)",
    "AliasSibling": "GRAMMAR §4.3/§9.4 (alias sibling)", "LocalCarrier": "GRAMMAR §7.5/§9 (local carrier)",
    "LocalCollection": "GRAMMAR §7.5/§9.2 (local collection)", "CastWidth": "GRAMMAR §8.6 (cast width)",
    "OrderNonNumeric": "GRAMMAR §8.1 (ordering non-numeric)", "LogicalNonBool": "GRAMMAR §8.1 (logic non-bool)",
    "LogicalBoolCarrier": "GRAMMAR §8.1 (logic carrier)", "CallbackSibling": "GRAMMAR §9.3 (func-point sibling)",
    "ReturnMissing": "GRAMMAR §6.4/§7.1 (missing return)", "ReturnUndeclared": "GRAMMAR §6.4 (undeclared return)",
    "ArithmeticNominal": "GRAMMAR §8.1 (arithmetic nominal)", "NonNullAlias": "GRAMMAR §9.4 (non-null alias)",
    "ScalarNil": "GRAMMAR §10.2 (scalar nil)",
}
LAB_REF = {
    "S001_scope": "GRAMMAR §5/§7.5 (graph field scope)", "S002_for": "GRAMMAR §7.8 (for forms)",
    "S003_out": "GRAMMAR §6.2/§6.5/§11.8 (out var)", "S004_callmode": "GRAMMAR §7.4 (wait/start)",
    "S005_unary": "GRAMMAR §8.1 (unary)", "S006_alias": "GRAMMAR §4.3/§9.4 (alias union/intersection)",
    "S007_vector": "GRAMMAR §9.1/§10.1 (vector)", "S008_bitwise": "GRAMMAR §8.1 levels 4-7 (bitwise)",
    "S009_cast": "GRAMMAR §8.6 (cast precedence)", "S010_collection": "GRAMMAR §9.2/§8.3 (collections)",
    "S011_editorgen": "GRAMMAR §3.3 + OB56 §3.1 (EditorGen property)",
    "S011a_editor_accept": "GRAMMAR §3.3 + OB56 §3.1 (EditorGen accept)",
    "S012_numeric": "GRAMMAR §2.8/§2.9 (numeric)", "S013_localstring": "GRAMMAR §10.1 (LocString)",
    "S014_platform_reject": "GRAMMAR §4.1 (platform)", "S015_readonly_reject": "GRAMMAR §4.1 (readonly)",
    "S016_ambiguous_import": "OB56 V-05 (ambiguous import)", "S017_async_result_reject": "GRAMMAR §4.7 (async result)",
    # Increment 0 (Phase 8R) stock probes, run fresh 2026-12-29.
    "I0P1_sibling_define_reject": "GRAMMAR §4.2/§9.2 (project nominal chain declaration)",
    "I0P2_enum_mirror_alias": "GRAMMAR §9 (same-mirror builtin identity)",
    "I0P3_number_bigfloat_accept": "GRAMMAR §8.1/§9.2 (Number/BigFloat assignability accept)",
    "I0P3_number_bigfloat_reject": "GRAMMAR §8.1/§9.2 (Number narrowing reject)",
    "I0P4_range_widget": "GRAMMAR §7.8/§9.2 (range element same-mirror define)",
    "I0P6_bigfloat_literals": "GRAMMAR §2.8/§2.9 (BigFloat literal encoding)",
    "I0P7_bigfloat_rounding": "GRAMMAR §2.8/§2.9 (BigFloat 18-digit rounding)",
    "I0P8_derived_sig": "GRAMMAR §9.3 (derived func/collection signature IDs)",
    "I0P9_postfix_alias_graph": "GRAMMAR §8.5/§3.3 (entity<alias-graph> postfix projection)",
}


def seed(case, source, ref, editor, assets_dir, files=None):
    d = REPO / assets_dir
    names = files or sorted(p.name for p in d.iterdir() if p.is_file())
    h = hashlib.sha256()
    for n in names:
        h.update(n.encode())
        h.update(b"\0")
        h.update((d / n).read_bytes())
        h.update(b"\0")
    return {"case": case, "source": source, "grammarRef": ref, "editorGenKind": editor,
            "assetsDir": assets_dir, "files": names, "fixtureSha256": h.hexdigest()}


def main():
    seeds = []
    for case_dir in sorted((REPO / "lab/stock-oracle/fixtures").iterdir()):
        if case_dir.is_dir():
            seeds.append(seed(case_dir.name, "lab", LAB_REF.get(case_dir.name, "GRAMMAR §13"), PVZ_EDITOR,
                              f"lab/stock-oracle/fixtures/{case_dir.name}"))
    for case_dir in sorted((REPO / "compiler/testdata/corpus").iterdir()):
        if case_dir.is_dir():
            seeds.append(seed("v1corpus_" + case_dir.name, "v1-corpus",
                              CORPUS_REF.get(case_dir.name, "GRAMMAR §13"), PVZ_EDITOR,
                              f"compiler/testdata/corpus/{case_dir.name}/Assets"))
    fx = REPO / "compiler/testdata/fixtures"
    for name in sorted(INVALID_REF):
        seeds.append(seed("v1invalid_" + name, "v1-invalid", INVALID_REF[name], PVZ_EDITOR,
                          f"compiler/testdata/fixtures/{name}/Assets"))
    seeds.append(seed("v1mini", "v1-fixture", "GRAMMAR §3/§5 (mini end-to-end)", PVZ_EDITOR,
                      "compiler/testdata/fixtures/mini/Assets"))
    seeds.append(seed("v1symbols", "v1-fixture", "GRAMMAR §4 (symbols)", PVZ_EDITOR,
                      "compiler/testdata/fixtures/symbols/Assets"))
    seeds.append(seed("v1enums", "v1-fixture", "GRAMMAR §4.4 (enums)", PVZ_EDITOR,
                      "compiler/testdata/fixtures/enums/Assets"))
    seeds.append(seed("v1carrier_accept", "v1-carrier", "GRAMMAR §9.2 (carrier accept)", CARRIER_EDITOR,
                      "compiler/testdata/fixtures/carrier-identity/accept/Assets"))
    for f in sorted((fx / "carrier-identity/reject/Assets").glob("*.fcg")):
        seeds.append(seed("v1carrier_" + f.stem, "v1-carrier",
                          CARRIER_REF.get(f.stem, "GRAMMAR §8/§9"), CARRIER_EDITOR,
                          "compiler/testdata/fixtures/carrier-identity/reject/Assets",
                          files=[f.name, "Types.fcc"]))
    seen = {}
    for s in seeds:
        if s["fixtureSha256"] in seen:
            s["run"] = False
            s["duplicateOf"] = seen[s["fixtureSha256"]]
        else:
            seen[s["fixtureSha256"]] = s["case"]
            s["run"] = True
    doc = {"schema": "craftland-seeds-v1", "generatedBy": "lab/stock-oracle/gen_seeds.py",
           "counts": {"total": len(seeds), "run": sum(1 for s in seeds if s["run"])},
           "seeds": seeds}
    OUT.write_text(json.dumps(doc, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    print(f"seeds={len(seeds)} run={doc['counts']['run']} dup={len(seeds) - doc['counts']['run']}")
    for s in seeds:
        if not s["run"]:
            print("dup:", s["case"], "->", s["duplicateOf"])


if __name__ == "__main__":
    main()
