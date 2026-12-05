Pod::Spec.new do |s|
  s.name           = 'MailEngine'
  s.version        = '0.1.0'
  s.summary        = 'The Postern Go mail engine (direct mode), embedded in the app process.'
  s.description    = 'Expo module wrapping the gomobile-built Engine.xcframework (Go package postern/hub/engine).'
  s.license        = { :type => 'Proprietary' }
  s.author         = 'Postern'
  s.homepage       = 'https://github.com/OWNER/postern'
  s.platforms      = { :ios => '16.4' }
  s.swift_version  = '5.9'
  s.source         = { git: '' }
  s.static_framework = true

  s.dependency 'ExpoModulesCore'

  s.source_files = '**/*.{h,m,swift}'
  s.exclude_files = 'Engine.xcframework/**/*'

  # Built by apps/mobile/scripts/build-engine.sh. When it is missing the module
  # still compiles (Swift `#if canImport(Engine)`) and reports the engine as
  # unavailable, so the app falls back to "through your Hub" mode.
  if File.exist?(File.join(__dir__, 'Engine.xcframework'))
    s.vendored_frameworks = 'Engine.xcframework'
    # The Go runtime inside the static framework needs libresolv (net package).
    s.libraries = 'resolv'
  else
    Pod::UI.warn 'MailEngine: ios/Engine.xcframework not found; run apps/mobile/scripts/build-engine.sh. Building without the in-app engine.'
  end

  s.pod_target_xcconfig = {
    'DEFINES_MODULE' => 'YES',
    'SWIFT_COMPILATION_MODE' => 'wholemodule'
  }
end
