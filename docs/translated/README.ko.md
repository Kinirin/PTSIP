<!-- AUTO-GENERATED: registry-driven Go projection; edit canonical README.md instead. -->
<p align="right">
  <a href="../../README.md">en</a> | ko
</p>

# PTSIP — Primary Lifecycle Ownership and Responsibility Isolation Policy

<!-- ptsip-readme-i18n: 02196b8bd1381c48493de72cff1d4a2295c04c03199c3fd112e4599272a38e90 -->

**PTSIP Proactive coding-agent 환경에 대한 정책 중심의 하네스 엔지니어링 시스템입니다.**

<!-- ptsip-readme-i18n: 8fb948949207cc7035fc58d384fe9c950124c6b8f0edbe92ae8f1428912368d6 -->

PTSIP 설계 의도, 기능적 목적, 건축 책임, 정책, 계획 및 권한 부여 경계를 대표하여 vibe 코딩 및 소프트웨어 엔지니어링을 지원합니다. AI reasoning을 필요로 하는 판단에서 deterministic 가공을 분리하십시오, 그래서 대리인은 반복적으로 재구성한 상황 보다는 오히려 결심한 결정을 재사용할 수 있습니다.

<!-- ptsip-readme-i18n: 28b277b615d7d24494b6cbab7c00fb1ef00836ea7982f23b5fc5e22ad7b4beb4 -->

사용자는 프로젝트, 기술 선택, 디렉토리 구조, 정책 및 데이터를 보유합니다. 프로그레시브 자동화는 설계 목적이며, 의도한 실행 또는 측정 비용 절감을 보장하지 않습니다.

<!-- ptsip-readme-i18n: fe184ad78fd5bd25b5b56d2ec2d68723f1b74501546513df51f70b0d887526ef -->

> **목적은 재사용합니다.** 책임이 존재하고 수명주기가 코드를 공유하기 전에 그것을 소유하는 것을 결정합니다.

<!-- ptsip-readme-i18n: c65bc30eaa46bc4ea9a3206cf9c80db560cd4a599d53f2b2bfad9c8534c54781 -->

## 공개 릴리스 및 구성 요소 버전

<!-- ptsip-readme-i18n: b923ca7dcc82dbd2f98f9c07e9c0394845fbf8bfe3438207be8c21d7ad3110c1 -->

패키지 0.3.9은 0.3.8 제품 생성의 정확한 유지 보수 릴리스입니다. 공식 엔진 또는 공구 버전을 변경하지 않고 내부 정책 문서의 무인 배포를 목표로합니다. 이름 * [GitHub 출시](https://github.com/Kinirin/PTSIP/releases) · [사이트맵](https://pypi.org/project/PTSIP/) 실제 출판 상태 및 유효한 artifacts를 위해.

<!-- ptsip-readme-i18n: a7f73fb32f8192772aa7e54f187ef24a3c043167c38cc657eb1c6a8dbe6541b9 -->

<!-- ptsip:declared-versions:start -->
### 현재 소스 선언

<!-- ptsip-readme-i18n: d98d3f98b4b82faad361bf17cd22c98a6faeea93462c75033de655a49e536954 -->

이 소스 선언입니다; 출판 증거는 위에 별도로 기록됩니다.

<!-- ptsip-readme-i18n: 5555d5307971fccb1eaaf92541a088c6c305d2d789053ae6c2a27929613bc602 -->

| 회사연혁 | 선언된 버전 |
| --- | --- |
| `engine.context` | `2.2.0` |
| `engine.discovery` | `3.6.0` |
| `engine.execution` | `3.0.0` |
| `engine.projection` | `2.5.0` |
| `engine.storage` | `3.0.0` |
| `engine.validation` | `4.5.0` |
| `package` | `0.3.9` |
| `profile` | `pp.3.00` |
| `tool` | `T.0.3.8.b3` |
<!-- ptsip:declared-versions:end -->

<!-- ptsip-readme-i18n: 2e3fbd7841a05158bf19feb21ede96c5e1285397949748042db1435dca3fd796 -->

[최근 게시된 GitHub 패키지 릴리즈 노트](https://github.com/Kinirin/PTSIP/releases/tag/ptsip-release-3b9b0952ab559b1234abe3fd8cde97a867750437)

<!-- ptsip-readme-i18n: 9535b10be9abb7a87788c3f5107c21822734a4507aeb464f8710fb8c4866b965 -->

## 빠른 시작

<!-- ptsip-readme-i18n: ea162130fa60cdc1216d5023ecd087837445bd3eac2f23aea6b798b4ddeb5a5d -->

Python 3.11 이상이 필요합니다. 플랫폼에 게시 된 릴리스 파일에서 호환 휠을 선택하십시오. 0.3.9이 출판 된 후, 활성 가상 환경에서 설치하십시오.

<!-- ptsip-readme-i18n: 2f445ca5c466c73850cff01c9c171ae896673caea92ffcc45345eba023abeb71 -->

```sh
python -m pip install --only-binary=:all: "PTSIP==0.3.9"
python -m pip show PTSIP
ptsip --version
```

<!-- ptsip-readme-i18n: b8dc9028b94aad19d755b49f7af95c794e1a82b6760f6a3f6a1c571c20376314 -->

패키지 및 도구 버전은 다른 구성 요소를 식별합니다. 자주 묻는 질문 [PyPI 파일](https://pypi.org/project/PTSIP/#files) 또는 [GitHub 출시](https://github.com/Kinirin/PTSIP/releases) 실제 플랫폼 태그와 hashes에 대 한. 다운로드한 호환성 바퀴는 또한 설치될 수 있습니다 `python -m pip install <downloaded-wheel>`. 프로필 아카이브는 기본 설치가 아닙니다.

<!-- ptsip-readme-i18n: 268e76bc2dd134a553b2cebe6b563a382f34bfd12ed96c49805d76a8e406ef26 -->

0.3.8 릴리스에는 Windows amd64, Linux amd64 및 Linux arm64 네이티브 artifacts가 있습니다. 각 대상에 대한 0.3.9의 가용성은 검증 및 출판물에 적용됩니다. 기본 ZIP 패키지의 경우, 일치 OS / CPU 릴리스 아카이브를 추출하고 문서 실행 가능한 레이아웃을 따르십시오.

<!-- ptsip-readme-i18n: 0f62ecdbc56721065510bb11b4e0bf460a518edcaffd7d4c8f8c0f98b481b5b5 -->

## 분류 기술

<!-- ptsip-readme-i18n: fed71b5fa3c82712952c75b96d32528ebb55017fed559395a9eb4961280ddf96 -->

PTSIP 별도의 사양, 승인 된 결정 권위, 프로젝트 소유 건축 선언 및 관찰 준수 증거. Evidence는 건축 권한이 없습니다. 정책, 계획 및 구현은 명백한 책임을 유지합니다.

<!-- ptsip-readme-i18n: a4dd20484beb8a9b7b4178db4b3d67947d66b2c14bf5772c8de97a2a22ff3f34 -->

0.3.8에 문서화 된 5 급 모델 도구 생성은:

<!-- ptsip-readme-i18n: c691fad5c74aa1110884403b8a50e62ce48636f3deb0c2143389741ea53348d2 -->

| 회사연혁 | 이름 * |
| --- | --- |
| `PRODUCT` | 제품 수명주기 책임 |
| `DEVELOPMENT_TOOLING` | 개발 Lifecycle 지원 |
| `DELIVERY` | 출시, 포장, 출판 및 배포 |
| `OPERATIONS` | Ongoing 포스트 배달 작업 및 유지 보수 |
| `NEUTRAL_CONTRACT` | Non-executable, 독립적 인 거버넌스와 계약 책임 |

<!-- ptsip-readme-i18n: 2d1bceda0c09bd3bf4259de24771b41b5b12bc0644102e1ab427d0079cf3577c -->

분류는 생명주기 의무, 파일명, 이사, 언어 또는 프레임워크를 따릅니다. `UNKNOWN`, `CONFLICT`, `INCOMPLETE` · `PENDING` 추가 분류는 없습니다. 이름 * `TOOLCHAIN` 입력은 장님으로 rewritten 이어야 합니다 `DEVELOPMENT_TOOLING`.

<!-- ptsip-readme-i18n: 7879b7c45548ce6fd6885d3d6fb63379ea9a67ffffb57aae2f0472bba9afa0a8 -->

책임 지도 v2는 분류, 역할, 유형의 관계 및 입증을 분리합니다. 문서화된 역할은 `IMPLEMENTATION`, `VERIFICATION`, `AUTOMATION`, `CONFIGURATION`, `DOCUMENTATION` · `GOVERNANCE`. 관계 포함 `IMPORTS`, `LINKS`, `LOADS`, `INVOKES`, `READS`, `GENERATES`, `BUILDS`, `PACKAGES`, `PUBLISHES`, `DEPLOYS`, `VERIFIES`, `MANAGES`, `DOCUMENTS`, `SPECIFIES` · `GOVERNS`.

<!-- ptsip-readme-i18n: 7945fdb9bbe4c098d1b27885749a899049892d7b6c8d9d79785d4b472b947f48 -->

문서 소스 모드는 `explicit`, `template` · `hybrid`. Materialization는 건축 권한을 전송하지 않고 파생된 효과적인 책임 지도를 일으킵니다. 템플릿 선택 및 프로젝트 오버라이드는 명시적 유지; 검증 및 소화는 소유권을 수립하지 않습니다.

<!-- ptsip-readme-i18n: dcaa281031e97283191553132c54f1e871bb5575d4bbf6b2c24615b4984d1532 -->

## 프로파일 선택과 도입

<!-- ptsip-readme-i18n: 0b8bf03dc634c238b434b2fe76075246404f6664b8bbc5911d6cde587deae768 -->

저장소 로컬 구성이 persisted 때, [`.ptsip/index.json`](../../.ptsip/index.json) canonical 네임스페이스 및 [`.ptsip/profiles/index.json`](../../.ptsip/profiles/index.json) Active Profile 선택 `default_profile`. 저장소 뿌리 `ptsip.yaml` 역사적인 마이그레이션 / 호환성 입력, 두 번째 활성 선언 권위.

<!-- ptsip-readme-i18n: 0b5e9383a1adcfde93888e9fbb92d199c903257ff520fe0a5e48ef3b967b888c -->

문서화된 CLI 경로를 사용하여 등록된 엔진 호환성 검사:

<!-- ptsip-readme-i18n: 101a1374f6a49fa2827cc8556840216fd23fd4d9fbe6f764282ceafb06762a04 -->

```sh
ptsip engines compatibility --json
```

<!-- ptsip-readme-i18n: 93e03114b6fffd002ef51c58684465749bb9bfd2acbb5ddd424e4e23b5bf706b -->

프로필 생성, 검증 및 마이그레이션은 채택을 승인하지 않거나 사용자 의도를 덮어. GitHub 좌표 결정 권한 사용 `refs/heads/ptsip-policy` 설정할 때만. 코디네이션 실패는 침묵적으로 관련 상점에 권한을 전송하지 않아야합니다.

<!-- ptsip-readme-i18n: 543b664fa7601015077f9196e6d18fa0dc6a9ceb509ff8dd8709bde84cd078dc -->

### Machine-readable 프로젝트 계약

<!-- ptsip-readme-i18n: 2988af02adeb223547ba5f2f7108a16d184d51e84cc31ed03fc8319b5cef3cda -->

더 보기 [schema 레지스트리](../../src/ptsip/schemas/config.json) 공공 정책 및 계획 구조 등록, 프로젝트 프로필 스키마 및 책임의 계약 (`RA_list`, `RAC_list`, `AEC_list`). 일반적인 계약 등록 개정 `v2` RBAC 버전 `ver.1.0` 자주 선언 [서버/버전](../../src/VERSION).

<!-- ptsip-readme-i18n: 4a0852f409d94c5d56c4f7c75eee6629ec24b60cee5ec3631f3186961864b030 -->

- 정책 계약은 정체성, 수명주기, 내용 및 규칙을 나타냅니다.
- 계획 계약은 정체성, 수명주기 및 작업 단위를 나타냅니다.
- Project Profile pp.3.00은 프로젝트 소유 아키텍처 정보를 나타냅니다. 발견, 검증, 전환 확인 및 pp.2.00에서 등록 마이그레이션을 지원합니다.
- RA, RAC 및 AEC 계약은 구조화된 책임과 권위 정보 및 참고 검증을 지원합니다.

<!-- ptsip-readme-i18n: c10c53467ca64a25e1011419644b03757b85f055c74bca6df2d5097ed51419fa -->

Invoking 작업시 해당 등록 요청 및 응답 계약을 사용하십시오. Semantic 의사 결정, 지원되지 않은 마이그레이션 및 프로젝트 채택은 사용자 권한을 유지. 내 계정 PTSIP 개발 정책은 소비자 프로젝트 정책이 아닙니다.

<!-- ptsip-readme-i18n: 061436551626be327ca0e5ea9b12b7245195fd990201b79663763ccecdf69d7a -->

## 네이티브 기반 엔진

<!-- ptsip-readme-i18n: cdcf3bfcc364373b8f147d33b05980fbb5d6c3dd75723f699fe8c2a2b6d746d6 -->

Go-based Tool은 등록된 네이티브 작업을 위한 일반적인 엔트리 포인트를 제공합니다. 6 독립적으로 내장 된 Rust 엔진은 언어 중립 계약, 표시, 실행 바인딩 및 운송 정의를 사용하여 명백한 책임을 구현합니다. Common Contract는 등록된 계약 조회, 구조적 검증 및 호환성 평가를 제공합니다. 등록 및 구조적 검증은 실행 권한을 부여하지 않습니다.

<!-- ptsip-readme-i18n: 0a6dd3beef595f1af60c9a25c0b80b182fd72a79a73faf65580b6967a3627d7c -->

| 제품 정보 | 등록된 책임 | 회사연혁 |
| --- | --- | --- |
| 설정하기 | 컨텍스트 취득, 적재, 신뢰성 주문, 저장소 스냅샷 | `context.load`, `context.order-dependencies`, `context.repository.snapshot` |
| 팟캐스트 | 계약 해상도, 레지스트리 및 직업 검사, 환경 및 프로필 발견 | `discovery.resolve`, `discovery.check-environment`, `discovery.profile.catalog` |
| 계정 관리 | Bounded invocation, 시도 및 중지 평가 | `execution.invoke`, `execution.assess-attempt`, `execution.assess-stop` |
| 사업소개 | 선택, 렌더링, 프로필 메타데이터 및 등록 마이그레이션 | `projection.select`, `projection.render`, `projection.migration.pp200-to-pp300` |
| 제품 정보 | 계약-바운드 공급자 mediation와 invocation | `storage.mediate`, `storage.invoke` |
| 인증 및 인증 | Schema, 계약, 유형 I/O, 계획, 정책, RBAC 및 단면도 체크 | `validation.schema`, `validation.policy.rules`, `validation.rbac.references` |

<!-- ptsip-readme-i18n: 31d41f60d971cfb2e8351dcf55be1bcf7bd37b7fbfb537beb0d2ff5e8163063d -->

더 보기 [공식적인 엔진 색인](../../src/ptsip/engines/index.json) 이 엔진의 51 작업을 선언합니다. 계획 작업은 해당 엔진에 속합니다. 별도의 등록 계획 엔진이 없습니다. 등록된 기능은 모든 입력 또는 통합이 지원되는 주장이 아닙니다.

<!-- ptsip-readme-i18n: 37a7b9e026b912f7f6e9b14db99f63b0ab3f9df1ff6ec1738ba324364ed166ce -->

### 검증 및 제한

<!-- ptsip-readme-i18n: a1782620bb3df1735dd1f4e605ca1861f5e49d833ae1af11c3fdac441d4d74ef -->

기본 검증 엔진은 구조적인 스키마 검증 외에도 계약별 검사를 지원합니다. 예를 들어, `validation.policy.identity`, `validation.policy.rules` · `validation.rbac.references` 주소 별도의 책임. 유효한 schema 결과는 semantic 정정, 허가 또는 완전한 프로젝트 준수를 증명하지 않습니다. 필요한 증거는 패스가 아닙니다.

<!-- ptsip-readme-i18n: 1c454e151119969336da80c519630d3ed5fe14ffe40b6d62b52dcc232591b8de -->

PTSIP 실험을 한다. 지원 주장은 등록 된 계약에 의해 경계, 실제적인 artifacts 및 확인 된 실행 조건. 외부 공급자 및 프로젝트 별 semantic 마이그레이션은 추가 통합 또는 AI 지원이 필요할 수 있습니다.

<!-- ptsip-readme-i18n: c37df9b9589064699d785b8040504306b0f69bccaa506243e097998381466616 -->

내부 지원 기능 정책 문서는 0.3.9에 의해 공급되지 않습니다. 해당 정책 참조가 유효한 누락 된 증거를 치료하지 않고 해결되지 않는 검증을 요구합니다.

<!-- ptsip-readme-i18n: b50888879356a6555b71914c35cc9cd5ee86842b93efff3691f3911e1fe40ee0 -->

### 상세 기술 문서

<!-- ptsip-readme-i18n: c15033138ce11a6a135e2da4bd75065f1b98ad0d68ca670ebe46a76af2ddde48 -->

- [공지사항](../releasenote/README.md)
- [공식 엔진 색인](../../src/ptsip/engines/index.json)
- [Schema 등록](../../src/ptsip/schemas/config.json)
- [Schema 참고 검증](../validation-schema-references.md)
- [문서 포맷 및 아카이브 계약](../../.ptsip/contracts/release/Platform/Common/releasenote.json)

<!-- ptsip-readme-i18n: e0775e6d76d74833cd954ea3f8f1e7e939f92246af5b0f1c2c3e92d4d041620d -->

## 라이선스 권한

<!-- ptsip-readme-i18n: 0ed51af0b127bcc59078a0f13e688d71bca4941a69fe58ca5653c6765bce3e14 -->

PTSIP 라이센스 당국은 아래에서 독점적으로 포함됩니다. [`License-Authority/`](../../License-Authority/). 기계 읽기 쉬운 입장 점은 입니다 [`License-Authority/license-authority.yaml`](../../License-Authority/license-authority.yaml), 그리고 통제 법적인 원본은 입니다 [`License-Authority/LICENSE.md`](../../License-Authority/LICENSE.md).

<!-- ptsip-readme-i18n: 14628a6a0ca002f678cd9fc046145f14ab421c0c95ae817ae40c007e19a7267e -->

현재 라이센스 당국에 의해 선언 된 수의 효과적인 시간은 `2026-09-15T00:00:00Z` (UTC).

<!-- ptsip-readme-i18n: cec2a9bde17c535fc98f493e00b5a995b690880c3bdff7699d7bb2f044a39f22 -->

다른 언어의 라이센스 관련 단어는 정보이며, 변경하거나 라이센스에 통합되지 않습니다. Entry는 선언된 트리거만 사용합니다. `License-Authority/license-authority.yaml`.

<!-- ptsip-readme-i18n: 4d3cfd47f9492904acbf3ea7a8fb44921dd4bd9544325ac0d8ce1f8bce62471e -->

### 언어와 프로젝트 상태

<!-- ptsip-readme-i18n: 98c9d314c30ae1b034174cb390d07e6126304f161d6aefbc5e655bedebd51b5e -->

이 영어 README는 운하 프로젝트 개요입니다. [관련 문서](./) 관련 상품 `main` 등록 된 Argos 번역 워크플로우를 사용; 번역은 영어 개요 또는 기계 학습 정책을 무시하지 않습니다.
