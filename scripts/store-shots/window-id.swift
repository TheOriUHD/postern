import CoreGraphics
import Foundation
let pid = Int(CommandLine.arguments[1])!
for w in (CGWindowListCopyWindowInfo([.optionAll], kCGNullWindowID) as! [[String:Any]]) where w[kCGWindowOwnerPID as String] as? Int == pid {
  let b = w[kCGWindowBounds as String] as! [String:Any]
  if (b["Height"] as! Double) > 200 { print(w[kCGWindowNumber as String]!, b["Width"]!, b["Height"]!, w[kCGWindowName as String] ?? "") }
}
