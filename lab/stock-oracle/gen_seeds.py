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
CARRIER_EDITOR = "fixture:compiler/testdata/corpus_v1/frontend-lexer-parser/fixtures/carrier-identity/EditorGen"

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
    # Increment 4 (Phase 8R) literal probes, run fresh 2026-12-29.
    "I4P1_leadzero": "GRAMMAR §2.8 (leading-zero octal reject)",
    "I4P2_int_forms": "GRAMMAR §2.8 (int literal forms base-0)",
    "I4P3_underscore_edge": "GRAMMAR §2.8 (underscore placement edge)",
    "I4P4_for_bounds_hex": "GRAMMAR §7.8/§2.8 (for bounds hex)",
    "I4P5_for_bounds_underscore": "GRAMMAR §7.8/§2.8 (for bounds underscore)",
    "I4P6_overflow_int": "GRAMMAR §2.8 (int64-max into int)",
    "I4P7_overflow_int64": "GRAMMAR §2.8/§2.9 (overflow into int64)",
    "I4P8_float_forms": "GRAMMAR §2.9 (float literal forms)",
    "I4P9_bigfloat_hexfloat": "GRAMMAR §2.9/§9.2 (hex float into BigFloat reject)",
    "I4P10_color_forms": "GRAMMAR §2.11 (color literal expansion)",
    "I4P11_color_badlen": "GRAMMAR §2.11 (color bad length reject)",
    "I4P12_rune_string": "GRAMMAR §2.13/§10.2 (rune literal into int)",
    "I4P13_imag": "GRAMMAR §2.10 (imaginary literal into float reject)",
    "I4P14_enum_seq": "GRAMMAR §4.4 (enum sequential values)",
    "I4P15_leadzero_only": "GRAMMAR §2.8 (legacy octal leading zero)",
    "I4P16_rune_string2": "GRAMMAR §2.13/§10.2 (rune literal forms)",
    "I4P17_enum_in_graph": "GRAMMAR §4.4/§5 (enum in graph)",
    "I4P18_bigfloat_intforms": "GRAMMAR §2.8/§2.9 (int forms into BigFloat)",
    "I4P19_string_forms": "GRAMMAR §2.12 (string escape forms)",
    "I4P20_enum_fcc": "GRAMMAR §4.4 (enum in header file)",
    "I4P21_bigfloat_intforms2": "GRAMMAR §2.8/§2.9 (prefixed int into BigFloat reject)",
    "I4P22_bigfloat_misc": "GRAMMAR §2.9 (BigFloat decimal forms)",
    "I4P23_enum_element": "GRAMMAR §4.4 (enum element carrier)",
    # Increment 5 (Phase 8R) stock probes, run fresh 2026-12-29.
    "I5P1_int_as_float": "GRAMMAR §8.6/§10.2 (int literal cast to float reads zero)",
    "I5P2_int_as_bigfloat": "GRAMMAR §8.6/§10.2 (int literal cast to BigFloat; stock panics)",
    "I5P3_float_as_int64": "GRAMMAR §8.6/§10.2 (float literal cast to int64 reads boxed zero)",
    "I5P4_float_as_bigfloat": "GRAMMAR §8.6/§10.2 (float literal cast to BigFloat; stock panics)",
    "I5P5_string_as_object": "GRAMMAR §8.6 (string literal cast to object; stock rejects target)",
    "I5P6_int_as_string": "GRAMMAR §8.6/§10.2 (int literal cast to string reads zero)",
    "I5P7_float_as_int": "GRAMMAR §8.6/§10.2 (float literal cast to int reads zero)",
    "I5P8_int_as_int64": "GRAMMAR §8.6/§10.2 (int literal cast to int64 keeps boxed value)",
    "I5P9_bool_as_int": "GRAMMAR §8.6/§10.2 (bool literal cast to int reads zero)",
    "I5P10_int_assign_float": "GRAMMAR §10.2 (int literal assigned to float encodes as int)",
    "I5P11_float_assign_int64": "GRAMMAR §8.1/§10.2 (float literal assigned to int64 rejected)",
    "I5P12_string_as_int": "GRAMMAR §8.6/§10.2 (string literal cast to int reads zero)",
    "I5P13_float_as_string": "GRAMMAR §8.6/§10.2 (float literal cast to string reads zero)",
    "I5P14_int_as_bool": "GRAMMAR §8.6/§10.2 (int literal cast to bool reads zero)",
    "I5P15_float_as_float": "GRAMMAR §8.6/§10.2 (float literal cast to float keeps value)",
    # Increment 6 (Phase 8R) operator probes, run fresh 2026-12-29.
    "I6P01_neg_int64_reject": "GRAMMAR §8.1 (unary minus int64 reject)",
    "I6P02_neg_string_reject": "GRAMMAR §8.1 (unary minus string reject)",
    "I6P03_neg_number_accept": "GRAMMAR §8.1 (unary minus Number accept)",
    "I6P04_neg_bigfloat_accept": "GRAMMAR §8.1 (unary minus BigFloat accept)",
    "I6P05_unary_accepts_batch": "GRAMMAR §8.1 (unary +float/-int/~int/!float accepts)",
    "I6P06_bitnot_number_reject": "GRAMMAR §8.1 (unary ~Number reject)",
    "I6P07_bitnot_float_reject": "GRAMMAR §8.1 (unary ~float reject)",
    "I6P08_bitnot_bool_reject": "GRAMMAR §8.1 (unary ~bool reject)",
    "I6P09_not_int64_accept": "GRAMMAR §8.1 (unary !int64 accept)",
    "I6P10_not_string_accept": "GRAMMAR §8.1 (unary !string accept)",
    "I6P11_not_vector_accept": "GRAMMAR §8.1 (unary !Vector3 accept)",
    "I6P12_not_nil": "GRAMMAR §8.1/§10.2 (unary !nil accept)",
    "I6P13_neg_vector_reject": "GRAMMAR §8.1 (unary minus Vector3 reject)",
    "I6P14_neg_enum_reject": "GRAMMAR §8.1 (unary minus int-enum reject)",
    "I6P15_arith_promotion_accepts": "GRAMMAR §8.1 (arithmetic promotion accepts)",
    "I6P16_mod_bigfloat_reject": "GRAMMAR §8.1 (arithmetic % BigFloat reject)",
    "I6P17_int64_plain_add_reject": "GRAMMAR §8.1/§9.2 (int64 plain binary reject)",
    "I6P18_int64_plain_add_float_reject": "GRAMMAR §8.1/§9.2 (int64+float plain binary reject)",
    "I6P19_string_sub_reject": "GRAMMAR §8.1 (string - string reject)",
    "I6P20_string_mul_int_reject": "GRAMMAR §8.1 (string * int reject)",
    "I6P21_bool_add_reject": "GRAMMAR §8.1 (bool + bool reject)",
    "I6P22_string_concat_accepts": "GRAMMAR §8.1 (string concat either side accepts)",
    "I6P23_enum_arith_reject": "GRAMMAR §8.1 (int-enum arithmetic reject)",
    "I6P24_stringenum_concat": "GRAMMAR §8.1 (string-enum + string concat accept)",
    "I6P25_bitwise_int64_reject": "GRAMMAR §8.1 (bitwise int64 reject)",
    "I6P26_shift_float_reject": "GRAMMAR §8.1 (shift by float reject)",
    "I6P27_eq_anypair_accepts": "GRAMMAR §8.1 (equality any-pair accepts)",
    "I6P28_order_string_reject": "GRAMMAR §8.1 (ordering string reject)",
    "I6P29_order_bool_reject": "GRAMMAR §8.1 (ordering bool reject)",
    "I6P30_order_nil_accepts": "GRAMMAR §8.1/§10.2 (ordering with nil accepts)",
    "I6P31_eq_nil_nil": "GRAMMAR §8.1/§10.2 (nil == nil accept)",
    "I6P32_order_vector_reject": "GRAMMAR §8.1 (ordering Vector3 reject)",
    "I6P33_order_intenum_accept": "GRAMMAR §8.1 (ordering int-enum accept)",
    "I6P34_order_stringenum_reject": "GRAMMAR §8.1 (ordering string-enum reject)",
    "I6P35_logical_int_reject": "GRAMMAR §8.1 (logical int reject)",
    "I6P36_logical_mixed_reject": "GRAMMAR §8.1 (logical mixed bool/int reject)",
    "I6P37_order_int64_bigfloat_accept": "GRAMMAR §8.1 (ordering int64/BigFloat accept)",
    "I6P38_vector_mismatch_reject": "GRAMMAR §8.1/§10.1 (Vector3+Vector2 reject)",
    "I6P39_vector_add_int_reject": "GRAMMAR §8.1/§10.1 (Vector3+int reject)",
    "I6P40_vector_mul_vector_reject": "GRAMMAR §8.1/§10.1 (Vector3*Vector3 reject)",
    "I6P41_vector_scale_accepts": "GRAMMAR §8.1/§10.1 (vector scale/sub accepts)",
    "I6P42_vector_div_reject": "GRAMMAR §8.1/§10.1 (vector/float: stock accepts via Mul; candidate divergence)",
    "I6P43_quaternion_add_reject": "GRAMMAR §8.1/§10.1 (Quaternion+Quaternion reject)",
    "I6P44_vector_string_concat": "GRAMMAR §8.1 (Vector3+string concat fallthrough accept)",
    "I6P45_compound_int64_accept": "GRAMMAR §7.6/§8.1 (compound int64 accepts)",
    "I6P46_compound_float_int64": "GRAMMAR §7.6/§8.1 (compound float+=int64: stock rejects; candidate divergence)",
    "I6P47_compound_bigfloat_mod_reject": "GRAMMAR §7.6/§8.1 (compound BigFloat %= reject)",
    "I6P48_compound_string_accept": "GRAMMAR §7.6/§8.1 (compound string+=int accept)",
    "I6P49_compound_bool_reject": "GRAMMAR §7.6/§8.1 (compound bool+= reject)",
    "I6P50_compound_bitwise_int64_reject": "GRAMMAR §7.6/§8.1 (compound int64 &= reject)",
    "I6P51_compound_bitwise_accepts": "GRAMMAR §7.6/§8.1 (compound bitwise int accepts)",
    "I6P52_indexed_compound_int64_accept": "GRAMMAR §7.6/§8.3 (indexed compound int64 accept)",
    "I6P53_indexed_compound_string": "GRAMMAR §7.6/§8.3 (indexed compound string accept)",
    "I6P54_indexed_compound_map_accept": "GRAMMAR §7.6/§8.3 (indexed compound map accept)",
    "I6P55_compound_vector_accepts": "GRAMMAR §7.6/§8.1 (compound vector: stock rejects at typing; candidate rejects at emit mode)",
    "I6P56_compound_vector_mulvec_reject": "GRAMMAR §7.6/§8.1 (compound vector*=vector reject)",
    "I6P57_axis_compound_accept": "GRAMMAR §7.6/§10.1 (vector axis compound accept)",
    "I6P58_compound_number_int64": "GRAMMAR §7.6/§8.1 (compound Number+=int64 accept)",
    "I6P59_compound_int_bigfloat": "GRAMMAR §7.6/§8.1 (compound int+=BigFloat reject: result does not fit)",
    "I6P60_compound_number_bigfloat": "GRAMMAR §8.1 (compound Number+=BigFloat accept)",
    # R1 (REA sweep 2027-01-02) unmapped-code probes.
    "R1P1_dup_field": "GRAMMAR §5 (duplicate graph field)",
    "R1P2_dup_listener": "GRAMMAR §4.8 (duplicate event listener)",
    "R1P3_userapi_fcc": "GRAMMAR §4 (user API in fcc header)",
    "R1P4_paren_callee": "GRAMMAR §8.4 (parenthesized callee; stock panics)",
    "R1P5_broken_param_arity": "GRAMMAR §9 (broken param type truncates signature)",
    "R1P6_start_not_async": "GRAMMAR §7.4 (start on non-async)",
}


def seed(case, source, ref, editor, assets_dir, files=None):
    d = REPO / assets_dir
    if not d.is_dir():
        raise SystemExit(f"gen_seeds: missing assets dir for {case}: {assets_dir}")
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
            ref = LAB_REF.get(case_dir.name)
            if ref is None:
                raise SystemExit(f"gen_seeds: lab fixture {case_dir.name} has no LAB_REF grammarRef")
            seeds.append(seed(case_dir.name, "lab", ref, PVZ_EDITOR,
                              f"lab/stock-oracle/fixtures/{case_dir.name}"))
    for case_dir in sorted((REPO / "compiler/testdata/corpus_v1/frontend-lexer-parser/corpus").iterdir()):
        if case_dir.is_dir():
            seeds.append(seed("v1corpus_" + case_dir.name, "v1-corpus",
                              CORPUS_REF.get(case_dir.name, "GRAMMAR §13"), PVZ_EDITOR,
                              f"compiler/testdata/corpus_v1/frontend-lexer-parser/corpus/{case_dir.name}/Assets"))
    fx = REPO / "compiler/testdata/corpus_v1/frontend-lexer-parser/fixtures"
    for name in sorted(INVALID_REF):
        seeds.append(seed("v1invalid_" + name, "v1-invalid", INVALID_REF[name], PVZ_EDITOR,
                          f"compiler/testdata/corpus_v1/frontend-lexer-parser/fixtures/{name}/Assets"))
    seeds.append(seed("v1mini", "v1-fixture", "GRAMMAR §3/§5 (mini end-to-end)", PVZ_EDITOR,
                      "compiler/testdata/corpus_v1/frontend-lexer-parser/fixtures/mini/Assets"))
    seeds.append(seed("v1symbols", "v1-fixture", "GRAMMAR §4 (symbols)", PVZ_EDITOR,
                      "compiler/testdata/corpus_v1/frontend-lexer-parser/fixtures/symbols/Assets"))
    seeds.append(seed("v1enums", "v1-fixture", "GRAMMAR §4.4 (enums)", PVZ_EDITOR,
                      "compiler/testdata/corpus_v1/frontend-lexer-parser/fixtures/enums/Assets"))
    seeds.append(seed("v1carrier_accept", "v1-carrier", "GRAMMAR §9.2 (carrier accept)", CARRIER_EDITOR,
                      "compiler/testdata/corpus_v1/frontend-lexer-parser/fixtures/carrier-identity/accept/Assets"))
    for f in sorted((fx / "carrier-identity/reject/Assets").glob("*.fcg")):
        seeds.append(seed("v1carrier_" + f.stem, "v1-carrier",
                          CARRIER_REF.get(f.stem, "GRAMMAR §8/§9"), CARRIER_EDITOR,
                          "compiler/testdata/corpus_v1/frontend-lexer-parser/fixtures/carrier-identity/reject/Assets",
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
    OUT.write_text(json.dumps(doc, indent=2, ensure_ascii=False) + "\n", encoding="utf-8", newline="\n")
    print(f"seeds={len(seeds)} run={doc['counts']['run']} dup={len(seeds) - doc['counts']['run']}")
    for s in seeds:
        if not s["run"]:
            print("dup:", s["case"], "->", s["duplicateOf"])


if __name__ == "__main__":
    main()
