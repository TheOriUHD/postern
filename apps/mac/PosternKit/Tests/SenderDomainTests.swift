import Testing
@testable import PosternKit

struct SenderDomainTests {
    @Test func companiesGetTheirSite() {
        #expect(SenderDomain.site(of: "no-reply@news.email.amazon.co.uk") == "amazon.co.uk")
        #expect(SenderDomain.site(of: "a@GitHub.com") == "github.com")
        #expect(SenderDomain.site(of: "a@mail.example.de") == "example.de")
    }

    @Test func peopleAndNonsenseDoNot() {
        #expect(SenderDomain.site(of: "someone@gmail.com") == nil)
        // Country variants and subdomains of public mail services are public too.
        #expect(SenderDomain.site(of: "someone@gmx.at") == nil)
        #expect(SenderDomain.site(of: "someone@mail.yahoo.co.uk") == nil)
        #expect(SenderDomain.site(of: "someone@localhost") == nil)
        #expect(SenderDomain.site(of: "no address") == nil)
        #expect(SenderDomain.site(of: "a@bad_host.com/x?y.com") == nil)
    }
}
