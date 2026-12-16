require "json"

package = JSON.parse(File.read(File.join(__dir__, "..", "package.json")))

Pod::Spec.new do |s|
  s.name         = "AimSdk"
  s.version      = package["version"]
  s.summary      = "AIM React Native native module"
  s.homepage     = "https://github.com/aim-im/aim-core-sdk"
  s.license      = package["license"]
  s.authors      = { "AIM" => "dev@aim.local" }
  s.platforms    = { :ios => "13.0" }
  s.source       = { :path => "." }
  s.source_files = "ios/**/*.{h,m,mm,swift}"

  s.dependency "React-Core"
  # 需要宿主提供 AIMSDK（Swift Package）与 Go 静态库；两者不在 pod 内重复分发。
  s.frameworks   = "AVFoundation", "CallKit"
  s.swift_version = "5.9"
end
