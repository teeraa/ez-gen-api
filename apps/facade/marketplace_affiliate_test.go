package facade

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestMarketplaceAffiliateShopAndProducts(t *testing.T) {
	fx := newMarketplaceFixture()
	ctx := context.Background()
	if _, err := fx.facade.CreateShop(ctx, fx.user, MarketplaceShopInput{Name: "x", Kind: "reseller"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("unknown kind: want ErrValidation, got %v", err)
	}
	seller, err := fx.facade.CreateShop(ctx, fx.user, MarketplaceShopInput{Name: "ร้านของฉัน"})
	if err != nil || seller.Kind != "seller" {
		t.Fatalf("default kind: %v %+v", err, seller)
	}
	shop, err := fx.facade.CreateShop(ctx, fx.user, MarketplaceShopInput{Name: "ช่อง TikTok ของฉัน", Kind: "affiliate"})
	if err != nil || shop.Kind != "affiliate" {
		t.Fatalf("affiliate shop: %v %+v", err, shop)
	}
	// The kind is fixed: an update cannot turn the channel into a store.
	if updated, err := fx.facade.UpdateShop(ctx, shop.ID, fx.user, MarketplaceShopInput{Name: "ช่องใหม่", Kind: "seller"}); err != nil || updated.Kind != "affiliate" {
		t.Fatalf("update must keep the kind: %v %+v", err, updated)
	}

	rate := func(v float64) *float64 { return &v }
	base := MarketplaceProductInput{Name: "รองเท้าแตะ", Price: 299, Stock: 50, SKU: "A1", AffiliatePlatform: "shopee",
		AffiliateURL: "s.shopee.co.th/abc", ProductURL: "https://shopee.co.th/product/1/2", CommissionRate: rate(12.5), SourceShop: "  ร้าน  รองเท้าดี ",
		TermsNote: "ห้ามอ้างว่ากันน้ำ"}
	for name, mutate := range map[string]func(*MarketplaceProductInput){
		"no affiliate link": func(in *MarketplaceProductInput) { in.AffiliateURL = "" },
		"bad platform":      func(in *MarketplaceProductInput) { in.AffiliatePlatform = "amazon" },
		"commission > 100":  func(in *MarketplaceProductInput) { in.CommissionRate = rate(120) },
		"script link":       func(in *MarketplaceProductInput) { in.AffiliateURL = "javascript:alert(1)" },
	} {
		in := base
		mutate(&in)
		if _, err := fx.facade.CreateProduct(ctx, shop.ID, fx.user, in); !errors.Is(err, ErrValidation) {
			t.Fatalf("%s: want ErrValidation, got %v", name, err)
		}
	}
	p, err := fx.facade.CreateProduct(ctx, shop.ID, fx.user, base)
	if err != nil {
		t.Fatalf("create affiliate product: %v", err)
	}
	if p.ShopKind != "affiliate" || p.SourceType != "manual_import" || p.AffiliatePlatform != "shopee" || p.CommissionRate == nil || *p.CommissionRate != 12.5 ||
		p.SourceShop != "ร้าน รองเท้าดี" || p.Stock != 0 || p.SKU != "" || p.Price != 299 || p.PriceCheckedAt == nil || p.TermsNote != "ห้ามอ้างว่ากันน้ำ" {
		t.Fatalf("affiliate product: %+v", p)
	}
	// The link is its own record, stored exactly as given (only the missing scheme is added).
	if len(p.Links) != 1 || p.Links[0].URL != "https://s.shopee.co.th/abc" || p.Links[0].Platform != "shopee" {
		t.Fatalf("first link: %+v", p.Links)
	}
	checked := *p.PriceCheckedAt
	in := base
	in.CommissionRate = nil
	fx.facade.now = func() time.Time { return time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC) }
	up, err := fx.facade.UpdateProduct(ctx, p.ID, fx.user, in)
	if err != nil || up.CommissionRate != nil || *up.PriceCheckedAt != checked || len(up.Links) != 1 {
		t.Fatalf("update keeping the price: %v %+v", err, up)
	}
	in.Price = 279
	if up, err = fx.facade.UpdateProduct(ctx, p.ID, fx.user, in); err != nil || *up.PriceCheckedAt == checked {
		t.Fatalf("a new price moves the check time: %v %+v", err, up)
	}

	// More links per product; never on a seller's product.
	l2, err := fx.facade.CreateLink(ctx, p.ID, fx.user, MarketplaceLinkInput{Platform: "tiktok_shop", URL: "https://vt.tiktok.com/zz", Label: " แคมเปญ 12.12 "})
	if err != nil || l2.Label != "แคมเปญ 12.12" {
		t.Fatalf("second link: %v %+v", err, l2)
	}
	own, err := fx.facade.CreateProduct(ctx, seller.ID, fx.user, base)
	if err != nil || own.ShopKind != "seller" || len(own.Links) != 0 || own.CommissionRate != nil || own.Stock != 50 || own.SKU != "A1" || own.AffiliatePlatform != "" {
		t.Fatalf("seller product: %v %+v", err, own)
	}
	if _, err := fx.facade.CreateLink(ctx, own.ID, fx.user, MarketplaceLinkInput{Platform: "shopee", URL: "https://x.co"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("link on a seller product: %v", err)
	}
	// A post records the link it used; a link of another product is refused.
	if pub, err := fx.facade.CreatePublish(ctx, p.ID, fx.user, MarketplacePublishInput{Platform: "tiktok_shop", PostedOn: "2026-11-12", LinkID: &l2.ID}); err != nil || pub.LinkID == nil || *pub.LinkID != l2.ID {
		t.Fatalf("publish with link: %v %+v", err, pub)
	}
	if err := fx.facade.DeleteLink(ctx, l2.ID, fx.user); err != nil {
		t.Fatalf("delete link: %v", err)
	}
	if _, err := fx.facade.CreatePublish(ctx, p.ID, fx.user, MarketplacePublishInput{Platform: "tiktok_shop", PostedOn: "2026-11-12", LinkID: &l2.ID}); !errors.Is(err, ErrValidation) {
		t.Fatalf("publish with a deleted link: %v", err)
	}
}

func TestMarketplacePostCaptionDisclosure(t *testing.T) {
	fx := newMarketplaceFixture()
	ctx := context.Background()
	shop, _ := fx.facade.CreateShop(ctx, fx.user, MarketplaceShopInput{Name: "ช่องของฉัน", Kind: "affiliate"})
	p, err := fx.facade.CreateProduct(ctx, shop.ID, fx.user, MarketplaceProductInput{Name: "รองเท้าแตะ", SellingPoints: "พื้นนุ่ม", AffiliatePlatform: "tiktok_shop", AffiliateURL: "https://vt.tiktok.com/x", TermsNote: "ห้ามบอกว่าลดราคา"})
	if err != nil {
		t.Fatalf("product: %v", err)
	}
	if _, err := fx.facade.PostCaption(ctx, p.ID, fx.user, MarketplaceCaptionInput{Platform: "facebook"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("unknown platform: %v", err)
	}
	fx.ai.reply = `{"caption":"เดินทั้งวันก็ยังสบาย ร้านเราส่งไว\nกดตะกร้าสีเหลืองดูรายละเอียดได้เลย","hashtags":["รองเท้าแตะ","#รองเท้า แตะ","รองเท้าแตะ","ของมันต้องมี"]}`
	out, err := fx.facade.PostCaption(ctx, p.ID, fx.user, MarketplaceCaptionInput{Platform: "tiktok_shop"})
	if err != nil {
		t.Fatalf("caption: %v", err)
	}
	if !out.AI || !strings.Contains(out.Full, "affiliate") || !strings.Contains(out.Full, marketplaceAIDisclosure) || !strings.Contains(fx.ai.prompt, "ไม่ใช่เจ้าของร้าน") || !strings.Contains(fx.ai.prompt, "ห้ามบอกว่าลดราคา") {
		t.Fatalf("affiliate caption must carry both disclosures: %+v", out)
	}
	if len(out.Hashtags) != 2 || out.Hashtags[0] != "#รองเท้าแตะ" || out.Hashtags[1] != "#ของมันต้องมี" {
		t.Fatalf("hashtags must be cleaned and unique: %v", out.Hashtags)
	}
	found := false
	for _, h := range out.Hits {
		found = found || h.RuleID == "affiliate-store-voice"
	}
	if !found || len(out.Checklist) < 2 || !strings.Contains(out.Checklist[1], "โชว์เคส") {
		t.Fatalf("store voice warning and affiliate checklist: %+v", out)
	}

	seller, _ := fx.facade.CreateShop(ctx, fx.user, MarketplaceShopInput{Name: "ร้านของฉัน"})
	own, _ := fx.facade.CreateProduct(ctx, seller.ID, fx.user, MarketplaceProductInput{Name: "เซรั่ม"})
	fx.facade.options.Analyzer = nil
	out, err = fx.facade.PostCaption(ctx, own.ID, fx.user, MarketplaceCaptionInput{Platform: "shopee"})
	if err != nil || out.AI || strings.Contains(out.Full, "affiliate") || !strings.Contains(out.Full, marketplaceAIDisclosure) || !strings.HasPrefix(out.Full, "เซรั่ม") {
		t.Fatalf("seller template caption: %v %+v", err, out)
	}
}
