package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	release "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/controller"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "registered release command required")
		os.Exit(2)
	}
	command := os.Args[1]
	f := flag.NewFlagSet(command, flag.ExitOnError)
	root := f.String("root", ".", "repository root")
	targets := f.String("targets", "package", "registered component selection")
	optional := f.String("optional-platforms", "", "explicit optional hosts")
	releaseType := f.String("release-type", "", "explicit registered release type")
	components := f.String("components", "", "explicit engine names for a component release")
	output := f.String("output", "", "derived selection output")
	selector := f.String("version", "", "Package base or exact identity")
	registryPath := f.String("registry", ".ptsip/engine/developer/Distribution/release/state/package-registry.json", "Package registry")
	python := f.String("python", "", "explicit target Python executable")
	selectionRef := f.String("selection", ".artifacts/release/selection.json", "verified selection")
	runID := f.Int64("run-id", 0, "original tooling-test run")
	resumeID := f.Int64("release-id", 0, "existing verified-source GitHub release ID")
	destination := f.String("destination", "github-pypi", "registered publication destination")
	inputRef := f.String("input", ".artifacts/release/verified", "original verified artifacts")
	wheel := f.String("wheel", "", "native source-bound wheel")
	receipt := f.String("receipt", "", "native wheel receipt from installed verification")
	engineProof := f.String("engine-proof", "", "independent engine source verification receipt")
	evidencePath := f.String("evidence", "", "admission evidence JSON (evaluate-admission)")
	previewPath := f.String("preview", "", "Publisher preview spec JSON (preview-publication)")
	verificationAttempt := f.Int64("verification-attempt", 0, "exact verification workflow attempt")
	nativeTarget := f.String("native-target", "", "registered native target for independent materialization")
	executorRole := f.String("executor-role", "", "self-declared role in current authenticated release request")
	dryRun := f.Bool("dry-run", true, "materialize a non-publishing release request only")
	coverageJSON := f.String("coverage-json", "", "three service-specific producing record coordinates (not verification assertions)")
	f.Parse(os.Args[2:])
	// Publication commands are reachable only through the independent CTRL
	// normative admission gate. No legacy developer policy resolver fallback.
	var value any
	var err error
	exitCode := 0
	switch command {
	case "evaluate-admission":
		var evidence *boundary.AdmissionEvidence
		evidence, err = release.ReadAdmissionEvidence(*root, *evidencePath)
		if err != nil {
			break
		}
		decision := release.EvaluateAdmission(*root, evidence)
		value = decision
		// Non-publishing condition evaluation: never publication authorization.
		if len(decision.Unsatisfied) > 0 {
			exitCode = 4
		}
	case "materialize-independent":
		service := ""
		switch *destination {
		case "github":
			service = boundary.ServiceGitHub
		case "pypi":
			service = boundary.ServicePyPI
		default:
			err = fmt.Errorf("select exactly one service for materialization")
		}
		if err != nil {
			break
		}
		var coverage []boundary.TargetVerificationCoordinate
		if *coverageJSON != "" {
			if err = json.Unmarshal([]byte(*coverageJSON), &coverage); err != nil {
				break
			}
		}
		value, err = release.MaterializeIndependentCandidate(*root, *output, release.IndependentSelection{
			Service: service, Platform: *nativeTarget, RunID: *runID, Attempt: *verificationAttempt,
		}, *executorRole, os.Getenv("PTSIP_RELEASE_REQUEST_DESTINATION"), *dryRun, coverage...)
	case "history-readiness":
		service := ""
		switch *destination {
		case "github":
			service = boundary.ServiceGitHub
		case "pypi":
			service = boundary.ServicePyPI
		default:
			err = fmt.Errorf("select exactly one service for historical comparison")
		}
		if err != nil {
			break
		}
		var source []byte
		source, err = release.Run(*root, "git", "rev-parse", "HEAD")
		if err == nil {
			value, err = release.AssessIndependentHistoryPreparation(*root, strings.TrimSpace(string(source)), *selector, release.IndependentSelection{Service: service, Platform: *nativeTarget, RunID: *runID, Attempt: *verificationAttempt})
		}
	case "preview-independent-presentation":
		var source []byte
		source, err = release.Run(*root, "git", "rev-parse", "HEAD")
		if err == nil {
			value, err = release.PrepareIndependentPresentation(*root, strings.TrimSpace(string(source)), *selector)
		}
	case "publish-independent-service":
		var result release.IndependentServiceResult
		result, err = release.ExecuteIndependentService(*root, *output, *destination)
		value = result
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			err = nil
			exitCode = 4
		}
	case "publish-independent":
		var evidence *boundary.AdmissionEvidence
		evidence, err = release.ReadAdmissionEvidence(*root, *evidencePath)
		if err != nil {
			break
		}
		var spec release.PreviewSpec
		spec, err = release.ReadPreviewSpec(*root, *previewPath)
		if err != nil {
			break
		}
		var result release.IndependentOperationResult
		result, err = release.ExecuteIndependentPublication(*root, spec, evidence)
		value = result
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			err = nil
			exitCode = 4
		}
	case "preview-publication":
		var spec release.PreviewSpec
		spec, err = release.ReadPreviewSpec(*root, *previewPath)
		if err != nil {
			break
		}
		var preview release.PublisherPreviewResult
		preview, err = release.PreviewPublication(*root, spec)
		value = preview
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			err = nil
			exitCode = 4
		}
	case "sync-version", "check-version":
		value, err = release.SyncPackageVersion(*root, command == "check-version")
	case "verify-native-wheel-receipt":
		value, err = release.VerifyNativeWheelReceipt(*root, *wheel, *receipt, *engineProof)
	case "admit-policy":
		err = release.AdmitCTRLPublicationPolicy(*root)
		if err == nil {
			value = map[string]string{"status": "CTRL_NORMATIVE_ADMITTED"}
		}
	case "prepare-publication":
		if *releaseType != "" {
			var requested release.Selection
			requested, err = release.ReleaseRequest(*root, *releaseType, *components, *optional)
			if err != nil {
				break
			}
			ids := []string{}
			for _, c := range requested.Components {
				if c.Kind == "engine" {
					ids = append(ids, "engine:"+c.ID)
				} else {
					ids = append(ids, c.ID)
				}
			}
			*targets = strings.Join(ids, ",")
		}
		value, err = release.PrepareServicePublication(*root, *targets, *optional, *output, *destination)
	case "admit", "prepare-shipping", "publish-carrier", "pypi-stage", "pypi-verify", "pypi-check", "record-package":
		var s release.Selection
		if command != "admit" && command != "prepare-shipping" {
			var manifest release.ShippingManifest
			err = release.ReadJSON(*root, *output+"/shipping-manifest.json", &manifest)
			s = manifest.Selection
		} else {
			err = release.ReadJSON(*root, *selectionRef, &s)
		}
		if err != nil {
			break
		}
		if command == "admit" {
			requested, e := release.Select(*root, *targets, *optional)
			if e != nil || requested.SelectionSHA != s.SelectionSHA {
				err = fmt.Errorf("requested publication selection differs from verified selection")
				break
			}
			err = release.AdmitVerification(*root, s, *runID)
			value = map[string]string{"status": "ADMITTED", "source_sha": s.SourceSHA, "selection_sha256": s.SelectionSHA}
			if err == nil && os.Getenv("GITHUB_OUTPUT") != "" {
				matrix := struct {
					Include []map[string]string `json:"include"`
				}{Include: []map[string]string{}}
				for _, c := range s.Components {
					if c.Kind != "profiles" {
						matrix.Include = append(matrix.Include, map[string]string{"component": c.ID})
					}
				}
				b, _ := json.Marshal(matrix)
				file, e := os.OpenFile(os.Getenv("GITHUB_OUTPUT"), os.O_WRONLY|os.O_APPEND, 0600)
				if e != nil {
					err = e
					break
				}
				fmt.Fprintf(file, "publication_matrix=%s\npypi_count=%d\n", b, len(matrix.Include))
				file.Close()
			}
		} else if command == "prepare-shipping" {
			value, err = release.PrepareShipping(*root, s, *runID, *inputRef, *output)
		} else if command == "pypi-check" {
			var m release.ShippingManifest
			m, err = release.Shipping(*root, s, *output)
			if err == nil {
				err = release.AdmitShipping(*root, m)
			}
			if err == nil {
				var count int
				count, err = release.RefreshStagedWheels(*root, *output, m)
				if err == nil {
					value = map[string]any{"status": "PASS", "upload_count": count}
					if outputPath := os.Getenv("GITHUB_OUTPUT"); outputPath != "" {
						file, openErr := os.OpenFile(outputPath, os.O_WRONLY|os.O_APPEND, 0600)
						if openErr != nil {
							err = openErr
						} else {
							_, err = fmt.Fprintf(file, "upload_required=%t\n", count > 0)
							if closeErr := file.Close(); err == nil {
								err = closeErr
							}
						}
					}
				}
			}
		} else if command == "pypi-stage" || command == "pypi-verify" {
			err = release.PyPIStage(*root, s, *output, command == "pypi-verify")
			if err == nil && command == "pypi-stage" {
				matrix := struct {
					Include []map[string]string `json:"include"`
				}{Include: []map[string]string{}}
				var manifest release.ShippingManifest
				manifest, err = release.Shipping(*root, s, *output)
				if err == nil {
					matrix.Include, err = release.PublicationTargets(*root, manifest, *output, *destination)
				}
				if err == nil && os.Getenv("GITHUB_OUTPUT") != "" {
					b, _ := json.Marshal(matrix)
					file, e := os.OpenFile(os.Getenv("GITHUB_OUTPUT"), os.O_WRONLY|os.O_APPEND, 0600)
					if e != nil {
						err = e
					} else {
						fmt.Fprintf(file, "publication_matrix=%s\npypi_count=%d\n", b, len(matrix.Include))
						file.Close()
					}
				}
			}
			value = map[string]string{"status": "PASS"}
		} else if command == "record-package" {
			err = release.RecordPackage(*root, s, *output)
			value = map[string]string{"status": "RECORDED"}
		} else {
			var manifest release.ShippingManifest
			manifest, err = release.Shipping(*root, s, *output)
			if err == nil {
				err = release.AdmitShipping(*root, manifest)
			}
			if err == nil {
				err = release.PublishCarrier(*root, s, *output, *resumeID)
			}
			value = map[string]string{"status": "PUBLISHED", "tag": s.Tag}
		}
	case "select":
		if *releaseType != "" {
			value, err = release.ReleaseRequest(*root, *releaseType, *components, *optional)
		} else {
			value, err = release.Select(*root, *targets, *optional)
		}
	case "resolve-package", "install-package", "identities":
		var registry release.Registry
		registry, err = release.PublishedRegistry(*root, *registryPath, "")
		if err != nil {
			break
		}
		var snapshot release.Snapshot
		snapshot, err = release.ResolvePackage(registry, *selector)
		if err != nil {
			break
		}
		value = snapshot
		if command == "install-package" {
			var composition release.Composition
			composition, err = release.ReadComposition(*root)
			if err != nil {
				break
			}
			if err = release.CompletePackage(snapshot, composition.Engines); err != nil {
				break
			}
			platform := runtime.GOOS + "-x64"
			if runtime.GOARCH != "amd64" && !(runtime.GOOS == "darwin" && runtime.GOARCH == "arm64") {
				err = fmt.Errorf("unregistered native Package installation host")
				break
			}
			if runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" {
				platform = "macos-arm64"
			}
			err = release.InstallPackage(snapshot, platform, *python, composition.Engines)
		}
		if command == "identities" {
			composition, e := release.ReadComposition(*root)
			if e != nil {
				err = e
				break
			}
			fmt.Print(release.IdentityText(snapshot, composition.SpecRevision, composition.SpecSource))
			return
		}
	default:
		err = fmt.Errorf("unregistered release command: %s", command)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if *output != "" && (command == "select" || command == "resolve-package") {
		p := *output
		if !filepath.IsAbs(p) {
			p = filepath.Join(*root, p)
		}
		if err := release.WriteJSON(p, value); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}
	json.NewEncoder(os.Stdout).Encode(value)
	if exitCode != 0 {
		os.Exit(exitCode)
	}
}
