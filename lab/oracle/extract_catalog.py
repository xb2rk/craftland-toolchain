#!/usr/bin/env python
"""G0 catalog extractor (Phase 8): stock fccompile.exe -> lab/oracle/catalog.json.

Deterministic: same binary + same pins => byte-identical catalog.
Templates are the bracketed "[Error_X] ..." string literals in the Go binary;
severity for Error_* codes is Error (ErrorSeverity_Error). Warning strings have
no bracketed code and are listed separately with status needs-probe.
"""
import hashlib
import json
import os
import pathlib
import re
import sys

REPO = pathlib.Path(__file__).resolve().parents[2]
_HOME = pathlib.Path.home()
_LOCAL = pathlib.Path(os.environ.get("LOCALAPPDATA", str(_HOME / "AppData" / "Local")))
_EXE_CANDIDATES = [
    _LOCAL / "Programs" / "Craftland Studio" / "resources" / "LocalData"
    / "Utilities" / "UGCLanguage" / "release" / "fccompile.exe",
    _HOME / ".vscode" / "extensions" / "craftlandstudio.ffugclanguage-1.12.1"
    / "library" / "release" / "fccompile.exe",
]
EXE = pathlib.Path(os.environ["FC_1140_EXE"]) if os.environ.get("FC_1140_EXE") else next(
    (p for p in _EXE_CANDIDATES if p.exists()), _EXE_CANDIDATES[0])
TOOLCHAIN = EXE.parent
EDITOR = pathlib.Path(os.environ.get(
    "FC_EDITOR_ROOT",
    pathlib.Path(os.environ["CRAFTLAND_PROJECTS_ROOT"]) / "PlantsVsZombiesFCC"
    / "Temp" / "UGCLanguage" / "editorGen"))
OUT = pathlib.Path(__file__).resolve().parent / "catalog.json"

# Codes already exercised by a pinned fixture (lab/stock-oracle 18 + V1 parity tables).
FIXTURE_VERIFIED = {
    "Error_AssignmentTypeNotMatch", "Error_CallNonServerMetaWithServer",
    "Error_NoReturnInAsyncFunc", "Error_GenericMissmatch", "Error_AsTypeToDiffEnum",
    "Error_NonNumericForComparison", "Error_NonNumericForArithmetic",
    "Error_NonBoolForLogic", "Error_MustReturnValue", "Error_NoReturnTypeDeclared",
    "Error_IdentifierUndefined", "Error_Readonly",
}

PHASE_SOURCE = {"Error_FilePathNotExist", "Error_PackageNotExist", "Error_PackageCircularRef",
                "Error_PackageAliasDuplicate", "Error_InvalidSymbolFile", "Error_RefFcgInFcc",
                "Error_UserAPIInFCC", "Error_ClientAndServerScriptRef"}
PHASE_PARSE = {"Error_CompileSyntaxError", "Error_PrecompileSyntaxError",
               "Error_ParsingTheExpression", "Error_VectorParsingError",
               "Error_BranchStatementAppendToElse", "Error_BranchStatementStartWithElse",
               "Error_InvalidIdentifier"}

# code -> (grammarRef, note). Default: OB56 semantic (bind phase).
TRIGGER = {
    "Error_AliasFailedSolve": ("GRAMMAR §4.3/§9.4", "alias RHS không giải được"),
    "Error_AliasInvalidCoexist": ("GRAMMAR §4.3/§9.4", "alias trộn | và &"),
    "Error_ArgsCountMissMatch": ("GRAMMAR §6.1/§8.4", "số đối số lệch signature"),
    "Error_AssignmentTypeNotMatch": ("GRAMMAR §7.6 + OB56 V-01", "strict/context conversion"),
    "Error_AsTypeToComponent": ("GRAMMAR §8.6", "cast đích là component type"),
    "Error_AsTypeToDiffEnum": ("GRAMMAR §8.6", "cast khác basic-type enum"),
    "Error_AsTypeUnknownExp": ("GRAMMAR §8.6", "as-expression chưa hỗ trợ"),
    "Error_AsyncCallFuncWithNotAsync": ("GRAMMAR §7.4/§4.7", "wait/start vào func không async"),
    "Error_BranchStatementAppendToElse": ("GRAMMAR §7.7", "thêm nhánh sau else"),
    "Error_BranchStatementStartWithElse": ("GRAMMAR §7.7", "khối bắt đầu bằng else"),
    "Error_CallFuncByInvalidFuncExp": ("GRAMMAR §8.4/§9.3", "gọi qua biểu thức không phải func-point"),
    "Error_CallMemberNotStatic": ("GRAMMAR §5/§8.2", "gọi member của script không static"),
    "Error_CallNonClientMetaWithClient": ("GRAMMAR §4.1", "client script dùng server-only meta"),
    "Error_CallNonServerMetaWithServer": ("GRAMMAR §4.1", "server script dùng client-only meta"),
    "Error_CallUndefAPI": ("GRAMMAR §3.3 + OB56 V-04/V-05", "gọi builtin chưa import"),
    "Error_CallUndefEvent": ("GRAMMAR §4.8 + OB56 §3.1", "gọi event chưa khai báo"),
    "Error_ClientAndServerScriptRef": ("GRAMMAR §4.1", "client/server script gọi lẫn nhau"),
    "Error_CompileSyntaxError": ("GRAMMAR §13 sourceFile", "lỗi cú pháp"),
    "Error_DefaultParamValueNotConst": ("GRAMMAR §6.2", "default param không phải hằng"),
    "Error_DefaultValueOnOutParam": ("GRAMMAR §6.2/§6.5", "out param có default"),
    "Error_DomainPassedAsValue": ("GRAMMAR §9.1 domainType", "domain đứng ở vị trí value"),
    "Error_DotAccessError": ("GRAMMAR §8.2", "'.' trên đối tượng không instance"),
    "Error_DuplicateIdentifier": ("GRAMMAR §4/§5", "khai báo trùng trong cùng scope"),
    "Error_EnumElementTypeMismatch": ("GRAMMAR §4.4", "element enum không đồng nhất carrier"),
    "Error_EnumTypeNotDefine": ("GRAMMAR §4.4", "enum chưa khai báo khi truy cập member"),
    "Error_ErrorCode": ("protobuf message", "không phải template người dùng — giữ để đối chiếu, không phát"),
    "Error_FilePathNotExist": ("GRAMMAR §3.3", "đường dẫn import không tồn tại"),
    "Error_ForLoopStepValueOmitted": ("GRAMMAR §7.8", "for-index thiếu step khi biên không hằng"),
    "Error_FuncDefMissAsync": ("GRAMMAR §4.7", "hàm có tiến trình async nhưng thiếu async"),
    "Error_GenericMissmatch": ("GRAMMAR §9.2 + OB56 V-01", "strict generic identity"),
    "Error_GenericMissTypeDecl": ("GRAMMAR §9.2", "thiếu forward type constraint cho generic"),
    "Error_IdentifierAmbiguous": ("OB56 V-05", "bare name trùng ở nhiều package"),
    "Error_IdentifierRedefinition": ("GRAMMAR §4/§5", "định nghĩa lại identifier"),
    "Error_IdentifierUndefined": ("GRAMMAR §8.2 + OB56 V-04", "identifier chưa khai báo"),
    "Error_IdentifierUndefinedInDomain": ("GRAMMAR §9.1 + OB56 V-04", "member chưa khai báo trong domain"),
    "Error_InvalidIdentifier": ("GRAMMAR §2.7", "identifier chứa ký tự đặc biệt"),
    "Error_InvalidSymbolFile": ("OB56 §3.4", "symbol file (EditorGen/Builtin) hỏng"),
    "Error_MisplacedBreak": ("GRAMMAR §7.2", "break ngoài vòng lặp"),
    "Error_MisplacedContinue": ("GRAMMAR §7.2", "continue ngoài vòng lặp"),
    "Error_MissingReturn": ("GRAMMAR §7.1/§6.4", "thiếu return statement"),
    "Error_ModifyScriptEvent": ("GRAMMAR §4.8", "sửa event do script định nghĩa"),
    "Error_ModifyScriptFunc": ("GRAMMAR §4.7", "sửa func do script định nghĩa"),
    "Error_MustReturnValue": ("GRAMMAR §6.4/§7.1", "func có result nhưng không return value"),
    "Error_NonBoolForLogic": ("GRAMMAR §8.1", "&&/||/! với toán hạng không bool"),
    "Error_NonNumericForArithmetic": ("GRAMMAR §8.1", "số học trên phi-số"),
    "Error_NonNumericForComparison": ("GRAMMAR §8.1", "so sánh trên phi-số không thứ tự được"),
    "Error_NonNumericForLoop": ("GRAMMAR §7.8", "for-index trên phi-số"),
    "Error_NoReturnInAsyncFunc": ("GRAMMAR §4.7", "async func khai báo result / return value"),
    "Error_NoReturnTypeDeclared": ("GRAMMAR §6.4", "return value trong func không result"),
    "Error_NoReturnValueInEvent": ("GRAMMAR §4.8", "event listener return value"),
    "Error_NotAGraph": ("GRAMMAR §3.1", "đối tượng không phải graph khi cần graph"),
    "Error_NotAGraphOrComponent": ("GRAMMAR §3.1/§4.6", "đối tượng không phải graph/component"),
    "Error_NotSupportFeature": ("GRAMMAR §0.4/§13", "construct ngoài §13 chưa hỗ trợ"),
    "Error_OutParamMissAssignment": ("GRAMMAR §6.3/§11.8", "out param chưa được gán trước return"),
    "Error_PackageAliasDuplicate": ("GRAMMAR §3.3", "trùng import alias"),
    "Error_PackageCircularRef": ("GRAMMAR §3.3", "import vòng"),
    "Error_PackageNotExist": ("GRAMMAR §3.3", "package không tồn tại"),
    "Error_ParamIsNotOut": ("GRAMMAR §6.5", "truyền out var vào param thường"),
    "Error_ParamIsOut": ("GRAMMAR §6.5", "truyền value vào out param"),
    "Error_ParsingTheExpression": ("GRAMMAR §13 expression", "lỗi parse biểu thức"),
    "Error_PartialDuplicate": ("GRAMMAR §4.2", "partial trùng trong một file"),
    "Error_PartialTypeNotMatch": ("GRAMMAR §4.2", "partial lệch type đích"),
    "Error_PrecompileSyntaxError": ("GRAMMAR §13 headerFile", "lỗi cú pháp tiền biên dịch"),
    "Error_PropInitNotConst": ("GRAMMAR §5", "khởi tạo property bằng giá trị không hằng"),
    "Error_QuaternionLiteralsWithVariable": ("GRAMMAR §10.1 vectorV", "Quaternion literal chứa biến"),
    "Error_Readonly": ("GRAMMAR §4.1/§4.6", "gán vào khai báo readonly"),
    "Error_RefFcgInFcc": ("GRAMMAR §3.2", "fcc tham chiếu fcg"),
    "Error_RequiredParamAfterDefault": ("GRAMMAR §6.2", "param bắt buộc sau param có default"),
    "Error_StartValueFuncInvoke": ("GRAMMAR §7.4", "start gọi func có return value"),
    "Error_SwitchDefault": ("GRAMMAR §1.3 V6", "switch chỉ có token, không có statement (mã dự phòng)"),
    "Error_SwitchValueRequired": ("GRAMMAR §1.3 V6", "switch selector/label thiếu value"),
    "Error_SymbolIdentifierDuplicate": ("GRAMMAR §4/§5", "trùng symbol từ mirror/EditorGen/project"),
    "Error_SymbolIdentifierUndefined": ("OB56 §3.1", "thiếu symbol (mirror/EditorGen)"),
    "Error_TupleCastSourceInvalid": ("GRAMMAR §4.5/§10.1 + OB56 V-03", "tuple cast từ nguồn không object/List<object>"),
    "Error_TupleFieldDuplicate": ("GRAMMAR §4.5", "tuple field trùng"),
    "Error_TupleFieldTypeMismatch": ("GRAMMAR §4.5", "tuple field sai kiểu"),
    "Error_TupleFieldUndefined": ("GRAMMAR §4.5", "tuple field chưa khai báo"),
    "Error_TupleTypeUndefined": ("GRAMMAR §4.5", "tuple type chưa khai báo"),
    "Error_TypeUndefined": ("GRAMMAR §9 + OB56 V-04", "type dùng trước khai báo"),
    "Error_UnableDetermineLocalVarType": ("GRAMMAR §7.5", "var local không suy được kiểu"),
    "Error_UnableDeterminePropertyType": ("GRAMMAR §5", "property không suy được kiểu"),
    "Error_UncompilableValue": ("GRAMMAR §10.2 + OB56 V-02", "literal/value không mã hoá được"),
    "Error_UnknownArithmeticType": ("GRAMMAR §8.1", "số học trên carrier chưa biết"),
    "Error_UnknownAssignmentOpType": ("GRAMMAR §7.6", "compound-assign trên carrier chưa biết"),
    "Error_UnknownAssignmentTargetType": ("GRAMMAR §7.6", "đích gán chưa hỗ trợ"),
    "Error_UnknownComparisonType": ("GRAMMAR §8.1", "so sánh trên carrier chưa biết"),
    "Error_UnknownCompileFailure": ("fallback", "lỗi tổng hợp không phân loại được"),
    "Error_UnknownFuncCallerType": ("GRAMMAR §8.4", "kiểu caller chưa hỗ trợ"),
    "Error_UnknownLogicType": ("GRAMMAR §8.1", "logic trên carrier chưa biết"),
    "Error_UnknownVectorArithmeticType": ("GRAMMAR §10.1/§8.1 + OB56 §3.2", "vector arithmetic không hợp lệ"),
    "Error_UnsupportedDynamicRef": ("GRAMMAR §8.2", "truy cập động không có khai báo component"),
    "Error_UnsupportedForRangeType": ("GRAMMAR §7.8", "range trên kiểu không hỗ trợ"),
    "Error_UserAPIInFCC": ("GRAMMAR §3.2", "định nghĩa user API trong fcc"),
    "Error_ValueFuncNonValue": ("GRAMMAR §6.4/§7.1", "func khai báo return nhưng không return"),
    "Error_VectorParsingError": ("GRAMMAR §10.1", "lỗi parse vector literal"),
}

WARNING_ANCHORS = [
    "Warning: NameSpaceInvoke",
    "WARNING: %v",
    "The variable has a shadow",
    "Deprecated content is used",
    "The content of the preview state is not stable",
    "Cannot compare %v with %v",
]


def sha256(path: pathlib.Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def cut_template(blob: bytes, start: int, next_start: int | None) -> str:
    end = next_start if next_start is not None else len(blob)
    seg = blob[start:end]
    # end of printable run
    m = re.search(rb"[^\x20-\x7e]", seg)
    if m:
        seg = seg[: m.start()]
    # Adjacent Go string literals are glued with no separator. A literal ends
    # where the next one begins: placeholder immediately followed by a letter
    # ("%vRoom", "%v'reflect"), sentence punctuation glued to a capital
    # ("...constantUGC", "...Syntarror!Room"), or a glued "https://" URL.
    cuts = []
    m = re.search(rb"%[a-zA-Z](['\")\]])?[A-Za-z]", seg)
    if m:
        cuts.append(m.start() + (3 if m.group(1) else 2))
    m = re.search(rb"[!.:][A-Z]", seg)
    if m:
        cuts.append(m.start() + 1)
    m = re.search(rb"[a-z]https://", seg)
    if m:
        cuts.append(m.start() + 1)
    m = re.search(rb"[a-z][0-9]{4,}", seg)
    if m:
        cuts.append(m.start() + 1)
    m = re.search(rb"%[a-zA-Z]>[A-Z]", seg)
    if m:
        cuts.append(m.start() + 3)
    m = re.search(rb"[a-z]reflect:", seg)
    if m:
        cuts.append(m.start() + 1)
    # Known glued-literal boundaries with no punctuation marker (verified in raw bytes).
    for marker, keep in ((b"componentinvalid", 9), (b"cautionreflect", 7)):
        j = seg.find(marker)
        if j >= 0:
            cuts.append(j + keep)
    if cuts:
        seg = seg[: min(cuts)]
    return seg.decode("ascii", "replace").strip()


def main() -> int:
    blob = EXE.read_bytes()
    matches = list(re.finditer(rb"\[Error_([A-Za-z0-9_]+)\] ", blob))
    codes = []
    for i, m in enumerate(matches):
        code = "Error_" + m.group(1).decode()
        nxt = matches[i + 1].start() if i + 1 < len(matches) else None
        template = cut_template(blob, m.end(), nxt)
        args = re.findall(r"%[a-zA-Z]", template)
        if code in PHASE_SOURCE:
            phase = "source"
        elif code in PHASE_PARSE:
            phase = "parse"
        else:
            phase = "bind"
        ref, note = TRIGGER.get(code, ("OB56 §3.2 / needs-probe", "chưa phân loại GRAMMAR §"))
        codes.append({
            "code": code,
            "template": template,
            "placeholders": args,
            "severity": "Error",
            "phase": phase,
            "triggerRule": ref,
            "note": note,
            "status": "fixture-verified" if code in FIXTURE_VERIFIED else "needs-probe",
        })
    codes.sort(key=lambda c: c["code"])
    warnings = []
    err_starts = sorted(m.start() for m in matches)
    for anchor in WARNING_ANCHORS:
        idx = blob.find(anchor.encode())
        if idx < 0:
            continue
        nxt = next((s for s in err_starts if s > idx), None)
        template = cut_template(blob, idx, nxt)
        warnings.append({
            "template": template[:220],
            "severity": "Warning",
            "phase": "bind",
            "triggerRule": "needs-probe",
            "status": "needs-probe",
        })
    catalog = {
        "schema": "craftland-stock-catalog-v1",
        "generatedBy": "lab/oracle/extract_catalog.py (deterministic; re-run must be byte-identical)",
        "pins": {
            "stockExeSha256": sha256(EXE),
            "builtinSymbolSha256": sha256(TOOLCHAIN / "BuiltinSymbol.json"),
            "editorGenSymbolSha256": sha256(EDITOR / "EditorGenSymbol.json"),
            "editorGenLibSha256": sha256(EDITOR / "EditorGenLib.fcc"),
        },
        "counts": {"errorCodes": len(codes), "warnings": len(warnings)},
        "codes": codes,
        "warnings": warnings,
    }
    text = json.dumps(catalog, indent=2, ensure_ascii=False) + "\n"
    OUT.write_text(text, encoding="utf-8", newline="\n")
    missing = [c["code"] for c in codes if c["code"] not in TRIGGER and not c["code"].startswith("Error_Error")]
    print(f"codes={len(codes)} warnings={len(warnings)} unclassified={missing}")
    print(f"wrote {OUT} sha256={hashlib.sha256(text.encode()).hexdigest()}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
