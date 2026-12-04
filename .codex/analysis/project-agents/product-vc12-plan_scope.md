# PTSIP 0.3.8 제품 이력 계약 검증

- `agent_id`는 `plan_scope`이며 등록된 이름은 Faraday다. [에이전트 정의](../../agents/plan_scope.toml)
- 조사 기준은 `main`의 `d97d2949378a7c3019853e3d96b5471f803d49a3`이다. 검증 명령은 이 커밋을 기준으로 작성한 제품 작업 트리에서 실행했다.
- 작업 범위는 VC-12의 등록 리소스, 이력 파일 및 증거의 정확한 경로와 파일·앵커 참조 검증이다. 유효한 근거는 `SFP-CNTR-0009/R-02`의 `SRC-0006.schema_publication_history_20261124` 및 VC-12의 `implementation_completion_requirement_20261125`다. [제품 정책](../../../src/policy/CNTR/SFP-CNTR-0009.yaml) · [버전 계획](../../../src/planning/0.3.8/ptsip-version-change.plan.json)

## 구현 및 검증

- 지정된 Git SHA에서 `src/VERSION`, 중앙 스키마 설정, Common Contract 매니페스트와 공식 엔진 등록을 읽는다. 현재 버전이 선언된 제품 스키마 6개와 엔진 Capability 계약 6개에서 소스와 Wheel 파일을 결합하고, 승인된 10개 도메인의 이력 및 증거 파일 경로를 산출한다. 엔진 구현과 Capability 버전의 독립성을 유지한다. 리소스 ID, 경로, 다이제스트 또는 출력 경로가 일치하지 않거나 중복되면 중단한다. [등록 인벤토리](../../../src/ptsip/ptsip_specification/history_inventory.go) · [도메인 매핑](../../../src/ptsip/ptsip_specification/history-domain-mapping.json)
- 이력 검증기는 게시 당시와 이력의 파일 경로 및 바이트가 같음을 검사하고 JSON Schema 앵커를 정확히 해석한다. 다른 위치나 내용, 누락된 앵커, 저장소 경계를 벗어난 경로는 거부한다. URN, 동적 참조 등에는 참조 소유자가 제공한 검증기가 필요하다. [파일·앵커 검증기](../../../src/ptsip/ptsip_specification/history_references.go) · [제품 테스트](../../../src/tests/ptsip/specification_history_test.go)
- `go -C src/tests/ptsip test -mod=readonly -count=1 -run TestSpecification .` 통과. 실제 Git 소스와 일치하는 모의 Wheel, 경로 충돌과 다이제스트 변조, 동일 파일·앵커 및 실패 사례를 확인했다.
- `go -C src/tests/ptsip test -mod=readonly -count=1 .` 통과 (`215.179s`). `go -C src/ptsip test -mod=readonly ./ptsip_specification`은 제품 패키지 컴파일을 통과했다. 공식 이력 파일은 생성하지 않았으며, 실제 게시, 설치본, 해당 변경의 GitHub Actions 검증은 이 실행의 증거에 포함되지 않는다.

## 남은 의존 관계

- VC-12 운영 연계에는 Release 소유자가 제공하는 실제 게시 증거, 정확한 소스 및 이력 조회, 등록된 참조 해석이 필요하다. 현재 공식 Policy와 Plan 루트에는 URN 참조가 있다. VC-01의 `src/schemas/engines/` 이동이 등록되면 Wheel 경로 매핑도 함께 확정해야 한다. [Policy 루트](../../../src/ptsip/schemas/policy/public-structure-policy.schema.json) · [Plan 루트](../../../src/ptsip/schemas/plan/public-structure-plan.schema.json) · [버전 계획](../../../src/planning/0.3.8/ptsip-version-change.plan.json)
- WU-14의 기존 `src/ptsip/migration/execution/direct/identity_rewrite.py`는 `1863bff0`에서 이미 제거됐다. 현재 엔진 인덱스에는 읽기 전용 `validation.profile.identity-rewrite`와 Projection의 변환 작업이 있다. Execution 등록은 범용 `execution.invoke` 및 두 평가 작업을 제공한다. 범용 호출은 정확한 계약·요청·산출물과 현재 권한을 재검증한다. 등록된 Profile 변경 operation과 기존 소유자 권한에서 Projection 증거를 통해 Execution 쓰기·롤백으로 이어지는 바인딩은 확인되지 않았다. [제거 커밋](https://github.com/Kinirin/PTSIP/commit/1863bff03ba0607574fc57d5f536f9fc66a79fc4) · [엔진 인덱스](../../../src/ptsip/engines/index.json) · [Execution 호출](../../../src/ptsip/engines/execution/src/invocation.rs) · [WU-14 결정](../../../src/planning/0.3.8/ptsip-schema-centralization.plan.json)
- SP-07의 `Draft.Under_coordination` 정확 문자열은 공식 Plan Lifecycle 스키마, 개발자 적합성 테스트 및 계획 증거에서 확인했다. 현재 소비 경로는 Common Contract 매니페스트의 스키마 의존성과 Wheel 공급을 따른다. 조사 범위에서 `plan-state-permission.json`의 활성 참조를 찾지 못했다. 효과 범위와 승인된 소비 경로 검토 후 별도 atomic cutover가 필요하다. [하위 작업](../../../src/planning/0.3.8/plan-state-permission.work.json) · [Plan Lifecycle](../../../src/ptsip/schemas/plan/plan-lifecycle.schema.json) · [Common Contract 매니페스트](../../../src/ptsip/common_contract/registry/manifest.json)
- Repository Index 전환은 WU-02A의 파일별 사용자 Profile 바인딩과 등록된 CLI 동작에 의존한다. `PROFILE_SELECTOR_DETAILS`, `INSTALL_PATCH_CONSENT_DETAILS`, `RA_RAC_AEC_PROFILE_CONTRACT`의 개별 결정이 해당 후속 작업의 선행 조건이다. [Repository Index 전환 계획](../../../src/planning/0.3.8/repository-index-to-ptsip-config.yaml)
