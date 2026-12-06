Pod::Spec.new do |s|
  s.name           = 'WatchLink'
  s.version        = '0.1.0'
  s.summary        = 'The iPhone side of the Postern Apple Watch app (WatchConnectivity).'
  s.description    = 'Hands the watch its own Hub sign-in, relays Hub requests for it, and opens conversations handed off from it. Formats: apps/watch/PosternWatchKit/Sources/PosternWatchKit/WatchLink.swift.'
  s.license        = { :type => 'Proprietary' }
  s.author         = 'Postern'
  s.homepage       = 'https://github.com/OWNER/postern'
  s.platforms      = { :ios => '16.4' }
  s.swift_version  = '5.9'
  s.source         = { git: '' }
  s.static_framework = true

  s.dependency 'ExpoModulesCore'
  s.frameworks = 'WatchConnectivity'

  s.source_files = '**/*.{h,m,swift}'

  s.pod_target_xcconfig = {
    'DEFINES_MODULE' => 'YES',
    'SWIFT_COMPILATION_MODE' => 'wholemodule'
  }
end
