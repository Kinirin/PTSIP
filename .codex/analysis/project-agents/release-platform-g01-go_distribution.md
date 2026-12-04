# Release 플랫폼 설정 및 오프라인 게시 준비 검증

- 생산자 `agent_id`는 `go_distribution`입니다. 정의는 `.codex/agents/go_distribution.toml`입니다.
- 기준 Git Revision은 `d97d2949378a7c3019853e3d96b5471f803d49a3`입니다. 작업 전 로컬 `main`과 원격 `refs/heads/main`이 일치했습니다.
- 작업 범위는 `developer/planning/0.3.8/build-release-platform-reconstruction.yaml`의 `plan-BR16 / WU-BR-016 / S02 / G01`과 `S08`의 오프라인 게시 준비입니다.

## 구현 근거 및 경계

- `developer/policy/ARCH/MPD-ARCH-5000.yaml`의 `SRC-0006` (`R-ID-BFFC918ACFC234D98E3E219B770C407B`)에 따라 `.github/config-release.json`이 선택한 플랫폼의 설정 경로와 진입점을 전달합니다. 각 플랫폼이 자체 설정 검증과 Build·검증·API 조회·게시 입력 분배를 맡습니다. `.github/release-config/{github,pypi}.schema.json`은 최신 `S02.platform_config_contracts`의 Draft 2020-12 스키마 객체와 각각 일치합니다.
- `.ptsip/engine/developer/Distribution/release/dispatch/`가 등록된 경로와 진입점을 검증하고 플랫폼이 반환한 결과를 전달합니다. `platforms/github/`와 `platforms/pypi/`는 각자의 입력, 결과, 오류 및 생산자 인계 계약을 구현합니다. 생산자는 산출물의 이름·버전·소스 Revision·대상·SHA-256 및 바이트 수를 검사합니다. 독립 Build 검증은 별도 단계에서 수행합니다.
- `S08`의 `DryRunRelease`와 `DryRunUpload`가 산출물 좌표와 내용 해시, 독립 검증기의 바이트 수·구성 검사·설정에 지정된 설치 검사 결과를 대조합니다. 검증 결과가 일치하면 선택 플랫폼의 오프라인 준비 결과와 `G04` 승인 보류 상태를 반환합니다. `SRC-0009` (`R-ID-EABD637B24F3BFC61D4EB7D4FB0E07B2`)의 실제 게시 승인 및 `G05_FOR_AUTOMATION`의 자동 실행 보류가 적용됩니다.

## 로컬 검증

```powershell
go -C developer/tests/build test -mod=readonly -count=1 ./github/... ./pypi/... ./router/... ./api/...
go -C .ptsip/engine/developer vet -mod=readonly ./Distribution/release/dispatch/... ./Distribution/release/platforms/...
go -C .ptsip/engine/developer run -mod=readonly . --validator contract-entry --root ../../.. --target developer/policy/ARCH/MPD-ARCH-5000.yaml
```

- 첫 명령의 다섯 패키지 테스트와 `go vet`이 통과했습니다. 잘못된 경로, 다른 플랫폼 설정, 계약 혼용, 잘못된 산출물이나 증거, 구성·설치 검증 실패가 거부됐습니다. 상대 플랫폼 설정을 손상시킨 테스트에서도 선택한 플랫폼의 오프라인 준비가 처리됐습니다. 테스트 산출물과 증거는 전용 Fixture입니다.
- 정책 검증기는 구조·소스 무결성·선언된 참조 검사에서 `CHECK_COMPLETED`, `VALID`를 반환했습니다. 검증 결과의 `publication_authorized`는 `false`입니다.
- 저장소 내 CLI 호출에서 `github.json`과 `pypi.json`의 부재를 각 플랫폼이 자체 오류로 반환했습니다. GitHub 태그·자산 이름 및 게시 자격 증명, PyPI 실제 게시 대상 및 인증 방식이 미확정입니다. 운영 설정 파일은 해당 필수값이 결정된 뒤 작성할 수 있습니다.
- 이 기록은 기준 Revision 위 작업 트리의 로컬 결과입니다. 실제 산출물 Build·설치와 최종 커밋 GitHub Actions 검증은 별도 확인 대상입니다. 실제 게시에는 G04 승인이 필요합니다.
